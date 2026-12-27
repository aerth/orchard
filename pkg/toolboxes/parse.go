package toolboxes

import (
	"encoding/json"
	"errors"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/aerth/mostly/mllm"
	"github.com/aerth/mostly/stackerr"
	"github.com/aerth/orchard/pkg/rege"
	"github.com/aerth/orchard/pkg/yoke"
)

var debugToolGen = os.Getenv("DEBUG_TOOL_GEN") == "1"

func parsePythonMetadata(filename string, content string) (description string, params OrchParams, requiredParamNames []string, features Features, err error) {
	if filename == "" {
		panic("filename cannot be empty")
	}
	if content == "" {
		panic("content cannot be empty")
	}
	var lines iter.Seq[string]
	if content[0] == '{' { // spec.json file
		description, params, requiredParamNames, features, err = parseJSONMetadata(filename, content)
		return
	} else {
		lines = strings.SplitSeq(content, "\n")
	}
	commentPrefix := "#"
	if strings.HasSuffix(filename, ".lua") {
		commentPrefix = "--"
	}
Lines:
	for line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#!") {
			continue Lines
		}
		if strings.HasPrefix(line, commentPrefix+commentPrefix) {
			continue Lines
		}
		if line == "" {
			continue Lines
		}
		if !strings.HasPrefix(line, commentPrefix) {
			if description != "" { // description was parsed, no args needed
				break Lines
			}
			continue Lines
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, commentPrefix)) // eg: Foo: bar

		if line == "" { // e.g. # comment block
			continue Lines
		}
		if debugToolGen {
			mllm.Slog().Info("Parsing metadata", "filename", filepath.Base(filename), "line", line)
		}

		// TOOL FEATURES
		if featureline, ok := strings.CutPrefix(line, "Feature:"); ok {
			featureline = strings.TrimSpace(featureline)   // " env:FOO" ==>  "env:FOO"
			arg1, arg2, _ := strings.Cut(featureline, " ") // Feature: env foo  (two words)
			arg1 = strings.TrimSpace(arg1)
			arg2 = strings.TrimSpace(arg2)
			if arg2 == "" {
				// e.g. # Feature: env:foo   (one word)
				pre, post, ok := strings.Cut(arg1, ":")
				if ok {
					arg1 = pre
					arg2 = post
				}
			}
			if debugToolGen {
				slog.Debug("found feature", "tool", filepath.Base(filename), "feature", arg1, "args", arg2)
			}
			features = append(features, Feature{
				Name: arg1,
				Args: arg2,
			})
			// see [processFeature]
			continue Lines
		}

		// TOOL DESCRIPTION
		if after, ok := strings.CutPrefix(line, "Description:"); ok {
			if description != "" {
				description += "\n"
			}
			description += strings.TrimSpace(after)
			continue Lines
		}

		// TOOL PARAMS
		if after, ok := strings.CutPrefix(line, "Param:"); ok {
			param, ok := addParam(filename, after, &requiredParamNames)
			if ok {
				if _, ok := params.ToMap()[param.Name]; ok {
					mllm.Slog().Warn("duplicate param", "name", param.Name, "tool_filename", filename)
					err = errors.Join(err, stackerr.Errorf("duplicate param %q in %q", param.Name, filename))
					continue Lines
				}
				params = append(params, param)
			}
			continue Lines
		}
		slog.Debug("done with line", "line", line)
	}
	if err != nil {
		return description, params, requiredParamNames, features, err
	}
	for _, feature := range features {
		if err = checkFeatureRequirements(filename, feature); err != nil {
			return description, params, requiredParamNames, features, err
		}
	}
	return description, params, requiredParamNames, features, err
}

// # Param:
func addParam(filename string, after string, requiredArgs *[]string) (OrchParam, bool) {
	paramStr := strings.TrimSpace(after)
	// Format: name - description [type] [optional/required]
	splparts := strings.SplitN(paramStr, " - ", 2)
	if len(splparts) == 0 {
		mllm.Slog().Warn("no param args")
		return OrchParam{}, false
	}
	paramName := strings.TrimSpace(splparts[0])
	if paramName == "" {
		mllm.Slog().Warn("no param name split")
		return OrchParam{}, false
	}

	var paramDesc string
	// # minimal lazy tool script: Param: name
	paramType := "string"

	var rem string
	// typical line
	// # WORD: param_name - rem
	// # Param: name - description goes here [type1] [optional]
	if len(splparts) > 1 { // split by -
		rem = strings.TrimSpace(strings.Join(splparts[1:], " "))
	}

	param := OrchParam{
		Name:        paramName,
		Description: paramDesc,
		Type:        yoke.PropertyType{paramType},
	}
	// eg: [string] [optional]
	bkidx := strings.Index(rem, "[")
	if bkidx > 0 {
		bracketContent := rem[bkidx:]
		paramDesc = strings.TrimSpace(rem[:bkidx]) // desc
		rem = ""
		if n := parseBracketWord(filename, bracketContent, &param); n == 0 {
			slog.Warn("no bracket words were found in tool script", "file", filename, "param", paramName)
		}
		if param.IsRequired {
			*requiredArgs = append(*requiredArgs, paramName)
		}
	}
	if rem != "" {
		paramDesc += rem
		mllm.Slog().Warn("TOOLBOX: assuming param is [string] -- add [string] to end of param description to hide this log message", "param", paramName, "remainder", rem, "full_description", paramDesc, "file", filepath.Base(filename))
	}
	return param, true
}

func parseBracketWord(filename string, bracketContents string, param *OrchParam) int {
	ss := rege.BracketTags(bracketContents)
	n := 0
	if len(ss) == 0 {
		slog.Warn("NO BRACKETS", "rem", bracketContents)
		return 0
	}
	for _, bracketContent := range ss {
		if verbose {
			slog.Warn("parsing bracket word", "word", bracketContent)
		}
		n++
		if bracketContent == "optional" || bracketContent == "required" {
			param.IsRequired = (bracketContent == "required")
			continue
		}
		if len(bracketContent) == 0 || bracketContent[0] == '[' {
			continue
		}
		// slice types, e.g. [slice/string] [slice/int] [slice/bool]
		if sliceOf, item, ok := strings.Cut(bracketContent, "/"); ok && (sliceOf == "slice" || sliceOf == "array") {
			itemType := "string" // default
			switch strings.ToLower(strings.TrimSpace(item)) {
			case "int", "integer", "number", "float", "double", "decimal":
				itemType = "number"
			case "bool", "boolean":
				itemType = "boolean"
			case "string":
				itemType = "string"
			default:
				slog.Warn("unknown slice item type in tool script", "type", item, "param_name", param.Name, "file", filepath.Base(filename))
			}
			param.Type = yoke.PropertyType{"array"}
			param.Properties = &yoke.Property{Items: map[string]any{"type": itemType}}
			continue
		}
		switch bracketContent {
		case "hidden":
			param.isSynthetic = true
		case "string", "integer", "boolean":
			param.Type[0] = bracketContent
		case "int", "number":
			param.Type[0] = "integer"
		case "bool":
			param.Type[0] = "boolean"
		case "float", "double", "decimal":
			param.Type[0] = "number"
		case "array", "list":
			param.Type[0] = "array"
		default:
			slog.Warn("unknown bracket word in tool script", "word", bracketContent, "param_name", param.Name, "file", filepath.Base(filename))
			n--
		}
	}
	if verbose {
		slog.Info("got brackets", "len", len(ss), "typ", param.Type[0], "required", param.Required)
	}
	return len(ss)
}

func parseJSONMetadata(_, content string) (description string, params OrchParams, requiredParamNames []string, features Features, err error) {
	var fn ToolFunction
	err = json.Unmarshal([]byte(content), &fn)
	if err != nil {
		err = stackerr.Errorf("failed to parse JSON tool spec: %v", err)
		return
	}
	return fn.Description, fn.Parameters.ToList(), fn.Parameters.Required, fn.Features, err
}

var verbose = debugToolGen //|| testing.Testing()
