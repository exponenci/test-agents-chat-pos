package runtime

import "testing"

func TestBuildPrompt_PreservesRequiredPriority(t *testing.T) {
	prompt := BuildPrompt(PromptInput{PlatformRules: "rules", AgentSpec: "agent", Policy: "policy", CurrentRun: "run", Memories: "large optional memory", UserInput: "user"}, 25)
	names := map[string]bool{}
	for _, section := range prompt.Sections {
		names[section.Name] = true
	}
	for _, required := range []string{"platform_rules", "agent_spec", "policy_and_capabilities", "current_run", "user_input"} {
		if !names[required] {
			t.Fatalf("required section %s was dropped", required)
		}
	}
	if len(prompt.Truncated) == 0 {
		t.Fatal("expected optional context truncation")
	}
}
