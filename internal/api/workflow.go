package api

import (
	"context"
	"errors"
	"sort"

	"connectrpc.com/connect"
	workflowv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1"
	"github.com/sigaziev/agents-chat-pos/internal/planner"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type WorkflowService struct {
	Coordinator *workflow.Coordinator
	Repository  workflow.Repository
	Planner     planner.Planner
}

func (s *WorkflowService) StartRun(_ context.Context, request *connect.Request[workflowv1.StartRunRequest]) (*connect.Response[workflowv1.StartRunResponse], error) {
	message := request.Msg
	if message.GetWorkspaceId() == "" || message.GetGoal() == "" || message.GetActorId() == "" || message.GetIdempotencyKey() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id, goal, actor_id and idempotency_key are required"))
	}
	plan := s.Planner
	plan.DefaultActor = message.GetActorId()
	run, _, err := s.Coordinator.StartRun(message.GetWorkspaceId(), message.GetGoal(), message.GetActorId(), message.GetIdempotencyKey(), plan.CreatePlan(message.GetGoal()))
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&workflowv1.StartRunResponse{Run: runToProto(run)}), nil
}
func (s *WorkflowService) CancelRun(_ context.Context, request *connect.Request[workflowv1.CancelRunRequest]) (*connect.Response[workflowv1.CancelRunResponse], error) {
	if err := s.Coordinator.CancelRun(request.Msg.GetWorkspaceId(), request.Msg.GetRunId()); err != nil {
		return nil, toConnectError(err)
	}
	run, err := s.Repository.Get(request.Msg.GetWorkspaceId(), request.Msg.GetRunId())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&workflowv1.CancelRunResponse{Run: runToProto(run)}), nil
}
func (s *WorkflowService) ApproveStep(_ context.Context, request *connect.Request[workflowv1.ApproveStepRequest]) (*connect.Response[workflowv1.ApproveStepResponse], error) {
	if err := s.Coordinator.ApproveStepWithToken(request.Msg.GetWorkspaceId(), request.Msg.GetRunId(), request.Msg.GetStepId(), request.Msg.GetApprovalToken()); err != nil {
		return nil, toConnectError(err)
	}
	run, err := s.Repository.Get(request.Msg.GetWorkspaceId(), request.Msg.GetRunId())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&workflowv1.ApproveStepResponse{Run: runToProto(run)}), nil
}
func (s *WorkflowService) ResumeRun(_ context.Context, request *connect.Request[workflowv1.ResumeRunRequest]) (*connect.Response[workflowv1.ResumeRunResponse], error) {
	if err := s.Coordinator.ResumeRun(request.Msg.GetWorkspaceId(), request.Msg.GetRunId()); err != nil {
		return nil, toConnectError(err)
	}
	run, err := s.Repository.Get(request.Msg.GetWorkspaceId(), request.Msg.GetRunId())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&workflowv1.ResumeRunResponse{Run: runToProto(run)}), nil
}
func (s *WorkflowService) GetRun(_ context.Context, request *connect.Request[workflowv1.GetRunRequest]) (*connect.Response[workflowv1.GetRunResponse], error) {
	run, err := s.Repository.Get(request.Msg.GetWorkspaceId(), request.Msg.GetRunId())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&workflowv1.GetRunResponse{Run: runToProto(run)}), nil
}
func (s *WorkflowService) ListRuns(_ context.Context, request *connect.Request[workflowv1.ListRunsRequest]) (*connect.Response[workflowv1.ListRunsResponse], error) {
	runs, err := s.Repository.List(request.Msg.GetWorkspaceId())
	if err != nil {
		return nil, toConnectError(err)
	}
	allowed := make(map[workflowv1.RunStatus]bool)
	for _, status := range request.Msg.GetStatuses() {
		allowed[status] = true
	}
	response := &workflowv1.ListRunsResponse{}
	for _, run := range runs {
		converted := runToProto(run)
		if len(allowed) == 0 || allowed[converted.Status] {
			response.Runs = append(response.Runs, converted)
		}
	}
	return connect.NewResponse(response), nil
}

func runToProto(run *workflow.Run) *workflowv1.Run {
	result := &workflowv1.Run{Id: run.ID, WorkspaceId: run.WorkspaceID, Goal: run.Goal, Status: workflowv1.RunStatus(run.Status), PlanVersion: run.PlanVersion, CreatedBy: run.CreatedBy, PolicySetId: run.PolicySetID, BlockedOnRunId: run.BlockedOnRunID, CreatedAt: timestamppb.New(run.CreatedAt), UpdatedAt: timestamppb.New(run.UpdatedAt)}
	ids := make([]string, 0, len(run.Steps))
	for id := range run.Steps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, stepID := range ids {
		step := run.Steps[stepID]
		result.Steps = append(result.Steps, &workflowv1.Step{Id: step.ID, RunId: step.RunID, Name: step.Name, Type: step.Type, DependencyIds: append([]string(nil), step.DependencyIDs...), ActorId: step.ActorID, RequiredCapability: step.RequiredCapability, Status: workflowv1.StepStatus(step.Status), InputArtifactIds: append([]string(nil), step.InputArtifactIDs...), OutputArtifactIds: append([]string(nil), step.OutputArtifactIDs...), Retry: &workflowv1.RetryPolicy{MaxAttempts: step.Retry.MaxAttempts, InitialBackoff: durationpb.New(step.Retry.InitialBackoff), MaxBackoff: durationpb.New(step.Retry.MaxBackoff), Multiplier: step.Retry.Multiplier}, Timeout: durationpb.New(step.Timeout), CompensationStepTemplateId: step.CompensationStepTemplateID, RiskLevel: uint32(step.RiskLevel), IsPivot: step.Pivot})
	}
	return result
}
func toConnectError(err error) error {
	switch {
	case errors.Is(err, workflow.ErrRunNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, workflow.ErrConflict):
		return connect.NewError(connect.CodeAborted, err)
	default:
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
}
