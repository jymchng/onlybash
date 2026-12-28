package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// Structured output (Claude Code's --json-schema): the task carries a JSON
// Schema in its metadata, the agent gets a structured_output tool whose
// parameters are that schema, and a valid call ends the run with the JSON
// as its answer.

const structuredToolName = "structured_output"

// structuredAttempts is after how many answers without the form a run fails,
// as calls or as text: Claude Code's variable and number.
func structuredAttempts() int {
	if n, ok := envvar.Digits(envvar.StructuredRetries); ok && n > 0 {
		return n
	}
	return 5
}

// errNoStructured ends a run whose answers never had the form.
var errNoStructured = errors.New("no result in the form of the JSON schema")

// wrongForm counts an answer without the form. After the last one it returns
// why the run fails.
func (st *runState) wrongForm(why string) error {
	st.misses++
	if most := structuredAttempts(); st.misses >= most {
		return errs.Errorf("%w after %d answers (%s): %s", errNoStructured, st.misses, envvar.StructuredRetries, why)
	}
	return nil
}

// taskSchema is the task's output schema, or nil.
func taskSchema(cfg *Config) map[string]any {
	if cfg.Task == nil {
		return nil
	}
	raw := strings.TrimSpace(cfg.Task.Metadata["json_schema"])
	if raw == "" {
		return nil
	}
	var schema map[string]any
	if json.Unmarshal([]byte(raw), &schema) != nil {
		return nil
	}
	return schema
}

func structuredOutputTool(schema map[string]any) tool {
	return tool{
		schema: model.ToolSchema{
			Name: structuredToolName,
			Description: "Return the final result in the format the user asked for; this ends the run.\n" +
				"- Call it once, when the task is done, with the result as the parameters. Its parameters are the required format.\n" +
				"- Do not answer in plain text instead: only this call delivers the result.",
			Parameters: schema,
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var value any
			if err := json.Unmarshal(raw, &value); err != nil {
				return errorResult("arguments are not JSON: %v", err)
			}
			if err := checkSchema(schema, value, "$"); err != nil {
				return errorResult("the result does not match the schema: %v. Call %s again with a corrected result.", err, structuredToolName)
			}
			compact, _ := json.Marshal(value)
			return toolResult{Data: map[string]any{"finished": true, "structured": string(compact)}}
		},
	}
}

// checkSchema is a small JSON Schema check: type, required, properties,
// items and enum. It catches the mistakes models make; it is not a full
// validator.
func checkSchema(schema map[string]any, v any, path string) error {
	if enum, ok := schema["enum"].([]any); ok && !inEnum(enum, v) {
		return errs.Errorf("%s is not one of %v", path, enum)
	}
	switch t, _ := schema["type"].(string); t {
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			return errs.Errorf("%s must be an object", path)
		}
		if req, ok := schema["required"].([]any); ok {
			for _, r := range req {
				if _, ok := obj[fmt.Sprint(r)]; !ok {
					return errs.Errorf("%s.%v is required", path, r)
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		for k, sub := range props {
			if val, ok := obj[k]; ok {
				if s, ok := sub.(map[string]any); ok {
					if err := checkSchema(s, val, path+"."+k); err != nil {
						return err
					}
				}
			}
		}
	case "array":
		arr, ok := v.([]any)
		if !ok {
			return errs.Errorf("%s must be an array", path)
		}
		if items, ok := schema["items"].(map[string]any); ok {
			for i, x := range arr {
				if err := checkSchema(items, x, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	case "string":
		if _, ok := v.(string); !ok {
			return errs.Errorf("%s must be a string", path)
		}
	case "integer":
		f, ok := v.(float64)
		if !ok || f != float64(int64(f)) {
			return errs.Errorf("%s must be an integer", path)
		}
	case "number":
		if _, ok := v.(float64); !ok {
			return errs.Errorf("%s must be a number", path)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return errs.Errorf("%s must be a boolean", path)
		}
	}
	return nil
}

func inEnum(enum []any, v any) bool {
	for _, e := range enum {
		if fmt.Sprint(e) == fmt.Sprint(v) {
			return true
		}
	}
	return false
}
