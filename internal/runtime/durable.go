package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type DurableWorker struct {
	ID           string
	Store        *PostgresInvocationStore
	Coordinator  *workflow.Coordinator
	Artifacts    artifact.Store
	Capabilities mcp.Client
	Actors       map[string]Actor
	Lease        time.Duration
	PollInterval time.Duration
}

func (w *DurableWorker) Run(ctx context.Context) error {
	if w.ID == "" || w.Store == nil || w.Coordinator == nil || w.Artifacts == nil || w.Capabilities == nil {
		return errors.New("durable worker is not configured")
	}
	if w.Lease <= 0 {
		w.Lease = time.Minute
	}
	if w.PollInterval <= 0 {
		w.PollInterval = 100 * time.Millisecond
	}
	for {
		claimed, err := w.Store.ClaimNext(ctx, w.ID, w.Lease)
		if errors.Is(err, ErrNoInvocation) || err != nil && err.Error() == "invocation not claimable" {
			if !waitContext(ctx, w.PollInterval) {
				return ctx.Err()
			}
			continue
		}
		if err != nil {
			return err
		}
		w.execute(ctx, claimed)
	}
}

func (w *DurableWorker) execute(parent context.Context, claimed ClaimedInvocation) {
	request := claimed.Request
	actor := w.Actors[request.ActorID]
	result := Result{}
	var invokeErr error
	if actor == nil {
		invokeErr = errors.New("actor not registered by worker")
	} else {
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		if !request.Deadline.IsZero() {
			var deadlineCancel context.CancelFunc
			ctx, deadlineCancel = context.WithDeadline(ctx, request.Deadline)
			defer deadlineCancel()
		}
		heartbeatDone := make(chan struct{})
		go func() {
			interval := w.Lease / 3
			if interval < time.Second {
				interval = time.Second
			}
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-heartbeatDone:
					return
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := w.Store.Renew(ctx, request.ID, claimed.LeaseToken, w.Lease); err != nil {
						cancel()
						return
					}
				}
			}
		}()
		result, invokeErr = actor.Invoke(ctx, InvocationContext{Invocation: request, Artifacts: w.Artifacts, Capabilities: w.Capabilities})
		close(heartbeatDone)
	}
	completed := workflow.InvocationResult{InvocationID: request.ID, RunID: request.RunID, StepID: request.StepID, ArtifactIDs: result.ArtifactIDs, Output: result.Output, CapabilityGap: result.CapabilityGap}
	status := "succeeded"
	if invokeErr != nil {
		status = "failed"
		var classified *ClassifiedError
		if errors.As(invokeErr, &classified) {
			completed.ErrorCode, completed.ErrorMessage, completed.Retryable, completed.UnknownEffect = classified.Code, classified.Message, classified.Retryable, classified.UnknownEffect
		} else {
			completed.ErrorCode, completed.ErrorMessage = "ACTOR_FAILED", invokeErr.Error()
		}
	}
	if result.CapabilityGap != "" {
		status = "blocked"
	}
	if err := w.Store.Complete(parent, request.ID, claimed.LeaseToken, status, completed); err != nil {
		return
	}
	for attempt := 0; attempt < 5; attempt++ {
		err := w.Coordinator.HandleInvocationResult(completed)
		if err == nil || errors.Is(err, workflow.ErrRunNotFound) {
			_ = w.Store.MarkDispatched(context.WithoutCancel(parent), request.ID)
			return
		}
		if !errors.Is(err, workflow.ErrConflict) {
			return
		}
		time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
	}
}

func waitContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
