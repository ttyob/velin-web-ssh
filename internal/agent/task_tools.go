package agent

func taskControlTools() []any {
	tool := func(name, description string, properties map[string]any, required []string) any {
		return map[string]any{"type": "function", "function": map[string]any{
			"name": name, "description": description,
			"parameters": map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false},
		}}
	}
	return []any{
		tool("finish_task", "Finish the original user task only after checking its outcome. Include actual verification evidence and any remaining limitations.", map[string]any{
			"message":      map[string]string{"type": "string", "description": "Final answer in the user's language"},
			"verification": map[string]string{"type": "string", "description": "Actual checks and their results; do not invent evidence"},
		}, []string{"message", "verification"}),
		tool("ask_user", "Wait for essential missing information or a user decision. State the specific question and why it prevents further progress.", map[string]any{
			"message": map[string]string{"type": "string", "description": "Specific question in the user's language"},
		}, []string{"message"}),
	}
}
