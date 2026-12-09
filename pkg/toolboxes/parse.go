package toolboxes

import (
	"encoding/json"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/orchard/pkg/yoke"
)

var debugToolGen = os.Getenv("DEBUG_TOOL_GEN") == "1"

func parsePythonMetadata(filename string, content string) (description string, params OrchParams, requiredParamNames []string, features Features) {
	if filename == "" {
		panic("filename cannot be empty")
	}
	if content == "" {
		panic("content cannot be empty")
	}
	var lines iter.Seq[string]
	if content[0] == '{' { // spec.json file
		description, params, requiredParamNames, features = parseJSONMetadata(filename, content)
		return
	} else {
		lines = strings.SplitSeq(content, "\n")
	}
	commentPrefix := "#"
	if strings.HasSuffix(filename, ".lua") {
		commentPrefix = "--"
	}
	for line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#!") {
			continue
		}
		if line == "" || !strings.HasPrefix(line, commentPrefix) {
			if description != "" {
				//			mllm.Slog().Warn("stopparse", "line", line)
				break
			}
			//		mllm.Slog().Warn("skipping", "line", line)
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, commentPrefix)) // eg: Foo: bar
		if line == "" {
			continue
		}
		if debugToolGen {
			mllm.Slog().Info("Parsing metadata", "filename", filepath.Base(filename), "line", line)
		}
		if after, ok := strings.CutPrefix(line, "Feature:"); ok {
			after = strings.TrimSpace(after)
			arg1, arg2, _ := strings.Cut(after, " ")
			arg1 = strings.TrimSpace(arg1)
			arg2 = strings.TrimSpace(arg2)
			features = append(features, Feature{
				Name: arg1,
				Args: arg2,
			})
			// see [processFeature]
			continue
		}
		if after, ok := strings.CutPrefix(line, "Description:"); ok {
			if description != "" {
				description += "\n"
			}
			description += strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(line, "Param:"); ok {
			paramStr := strings.TrimSpace(after)
			// Format: name - description [type] [optional/required]
			splparts := strings.SplitN(paramStr, " - ", 2)
			if len(splparts) == 0 {
				mllm.Slog().Warn("no param args")
				continue
			}
			paramName := strings.TrimSpace(splparts[0])
			if paramName == "" {
				mllm.Slog().Warn("no param name split")
				continue
			}

			var paramDesc string
			paramType := "string"
			isRequired := true

			if len(splparts) > 1 { // split by -
				rem := strings.TrimSpace(strings.Join(splparts[1:], " "))
				// Extract type and optional/required indicators if specified
				if strings.Contains(rem, "[") { // eg: [string] [optional]
					// Extract parameter description up to the first bracket
					idx := strings.Index(rem, "[")
					paramDesc = strings.TrimSpace(rem[:idx])

					bracketContent := rem[idx:]
					if strings.Contains(bracketContent, "optional") {
						isRequired = false
					} else if strings.Contains(bracketContent, "required") {
						isRequired = true
					} else if strings.Contains(bracketContent, "hidden") {
						paramType = "hidden"
					} else if strings.Contains(bracketContent, "int") {
						paramType = "integer"
					} else if strings.Contains(bracketContent, "bool") {
						paramType = "boolean"
					} else if bracketContent == "string" {
						// already
					} else {
						mllm.Slog().Warn("unhandled bracket word", "v", bracketContent)
					}
				} else if rem != "" {
					paramDesc += rem
					mllm.Slog().Warn("TOOLBOX: assuming param is [string] -- add [string] to end of param description to hide this log message", "param", paramName, "remainder", rem, "full_description", paramDesc, "file", filename)
				}
			}
			if isRequired {
				requiredParamNames = append(requiredParamNames, paramName)
			}

			params = append(params, OrchParam{
				Name:        paramName,
				Description: paramDesc,
				Type:        yoke.PropertyType{paramType},
			})
		}
	}
	return description, params, requiredParamNames, features
}

func parseJSONMetadata(_, content string) (description string, params OrchParams, requiredParamNames []string, features Features) {
	var fn ToolFunction
	err := json.Unmarshal([]byte(content), &fn)
	if err != nil {
		slog.Error("parseJSONMetadata", "err", err)
		return
	}
	return fn.Description, fn.Parameters.ToList(), fn.Parameters.Required, fn.Features
}
