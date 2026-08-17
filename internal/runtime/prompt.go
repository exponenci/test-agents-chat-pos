package runtime

import (
	"strings"
)

type PromptSection struct{ Name, Content string }
type PromptInput struct {
	PlatformRules, AgentSpec, Policy, CoreProfile, CurrentRun, WorkingSet, Memories, Episodes, Artifacts, UserInput, Tools string
}
type Prompt struct {
	Sections   []PromptSection
	Truncated  []string
	Characters int
}

// BuildPrompt preserves the normative priority order and truncates only from
// lower-priority optional context. Tools remain last for provider APIs that
// represent them separately.
func BuildPrompt(input PromptInput, maxCharacters int) Prompt {
	sections := []PromptSection{{"platform_rules", input.PlatformRules}, {"agent_spec", input.AgentSpec}, {"policy_and_capabilities", input.Policy}, {"core_profile", input.CoreProfile}, {"current_run", input.CurrentRun}, {"working_set", input.WorkingSet}, {"retrieved_memory", input.Memories}, {"episodes", input.Episodes}, {"artifact_summaries", input.Artifacts}, {"user_input", input.UserInput}, {"tools", input.Tools}}
	if maxCharacters <= 0 {
		maxCharacters = 32000
	}
	prompt := Prompt{}
	required := map[string]bool{"platform_rules": true, "agent_spec": true, "policy_and_capabilities": true, "current_run": true, "user_input": true}
	for _, section := range sections {
		content := strings.TrimSpace(section.Content)
		if content == "" {
			continue
		}
		cost := len(content)
		if prompt.Characters+cost > maxCharacters && !required[section.Name] {
			prompt.Truncated = append(prompt.Truncated, section.Name)
			continue
		}
		if prompt.Characters+cost > maxCharacters {
			remaining := maxCharacters - prompt.Characters
			if remaining < 0 {
				remaining = 0
			}
			content = content[:min(remaining, len(content))]
			prompt.Truncated = append(prompt.Truncated, section.Name)
			cost = len(content)
		}
		prompt.Sections = append(prompt.Sections, PromptSection{Name: section.Name, Content: content})
		prompt.Characters += cost
	}
	return prompt
}
