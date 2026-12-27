package toolboxes

import (
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

func TestParseToolScript(t *testing.T) {
	t.Run("should-required-integer", func(t *testing.T) {
		script := `
# Description: Set the temperature of the air-conditioner.
# Param: temperature - The temperature to set the air-conditioner to [int] [required]
`
		description, params, requiredParamNames, features, _ := parsePythonMetadata("tester1.bash", script)
		if verbose {
			slog.Info("got params", "params", params)
		}
		if !slices.Contains(requiredParamNames, "temperature") {
			t.Error("temperature not required")
		}
		if !params[0].Type.Is("integer") {
			t.Error("temperature not integer")
		}
		if description != "Set the temperature of the air-conditioner." {
			t.Error("description not set")
		}
		if len(features) != 0 {
			t.Error("should not be features")
		}
	})
	t.Run("should-default-to-string-required", func(t *testing.T) {
		script := `
# Description: Simple action.
# Param: name - The user name [required]
`
		description, params, requiredParamNames, features, _ := parsePythonMetadata("test.bash", script)
		if !slices.Contains(requiredParamNames, "name") {
			t.Error("name should be required")
		}
		if !params[0].Type.Is("string") {
			t.Errorf("expected default string, got %v", params[0].Type)
		}
		if len(features) != 0 {
			t.Error("should not be features")
		}
		if description != "Simple action." {
			t.Error("description not set")
		}
	})

	t.Run("should-handle-optional-list", func(t *testing.T) {
		script := `
# Description: Batch action.
# Param: items - A list of items [list] [optional]
`
		description, params, requiredParamNames, features, _ := parsePythonMetadata("test.bash", script)
		if slices.Contains(requiredParamNames, "items") {
			t.Error("items should not be required")
		}
		if !params[0].Type.Is("array") {
			t.Errorf("expected array, got %v", params[0].Type)
		}
		if len(features) != 0 {
			t.Error("should not be features")
		}
		if description != "Batch action." {
			t.Error("description not set")
		}
	})

	t.Run("should-handle-slice-string", func(t *testing.T) {
		script := `
# Description: Copy files.
# Param: paths - The paths to copy [slice/string] [required]
`
		_, params, requiredParamNames, _, err := parsePythonMetadata("test.bash", script)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(requiredParamNames, "paths") {
			t.Error("paths should be required")
		}
		if !params[0].Type.Is("array") {
			t.Fatalf("expected array, got %v", params[0].Type)
		}
		if params[0].Properties.Items == nil {
			t.Fatal("expected items schema")
		}
		m, _ := json.Marshal(params[0])
		if !strings.Contains(string(m), `"items":{"type":"string"}`) {
			t.Errorf("expected string items, got %s", m)
		}
	})
	t.Run("should-handle-slice-int", func(t *testing.T) {
		script := `
# Description: Numbers.
# Param: nums - Numbers [slice/int] [optional]
`
		_, params, _, _, err := parsePythonMetadata("test.bash", script)
		if err != nil {
			t.Fatal(err)
		}
		if !params[0].Type.Is("array") {
			t.Fatalf("expected array, got %v", params[0].Type)
		}
		m, _ := json.Marshal(params[0])
		if !strings.Contains(string(m), `"items":{"type":"number"}`) {
			t.Errorf("expected number items, got %s", m)
		}
	})

	t.Run("should-handle-hidden-boolean", func(t *testing.T) {
		script := `
# Description: Admin action.
# Param: is_admin - Admin status [bool] [hidden]
`
		description, params, _, _, _ := parsePythonMetadata("test.bash", script)
		if !params[0].Type.Is("boolean") {
			t.Errorf("expected boolean, got %v", params[0].Type)
		}
		if !params[0].isSynthetic {
			t.Errorf("expected hidden type, got %v", params[0].Type)
		}
		if description != "Admin action." {
			t.Error("description not set")
		}
	})
	t.Run("should-fail-on-duplicate-param-names", func(t *testing.T) {
		script := `
# Description: Duplicate test.
# Param: id - Unique ID [int]
# Param: id - Another ID [string]
`
		description, params, _, _, err := parsePythonMetadata("test.bash", script)
		if description != "Duplicate test." {
			t.Error("description not set")
		}
		if len(params) != 1 {
			t.Errorf("expected 1 param, got %d: %v", len(params), params)
		}
		if !params[0].Type.Is("integer") {
			t.Errorf("expected integer , got %v", params[0].Type)
		}
		if err == nil {
			t.Error("expected error, got nil")
		}
	})
	t.Run("should-handle-no-description-no-params", func(t *testing.T) {
		script := `
`
		description, params, requiredParamNames, features, err := parsePythonMetadata("empty.bash", script)
		if description != "" {
			t.Errorf("expected empty description, got %q", description)
		}
		if len(params) != 0 {
			t.Errorf("expected 0 params, got %d", len(params))
		}
		if len(requiredParamNames) != 0 {
			t.Errorf("expected 0 required params, got %d", len(requiredParamNames))
		}
		if len(features) != 0 {
			t.Errorf("expected 0 features, got %d", len(features))
		}
		if err != nil {
			t.Error(err)
		}
	})

	t.Run("should-handle-description-no-params", func(t *testing.T) {
		script := `
# Description: Just a description.
`
		description, params, requiredParamNames, features, err := parsePythonMetadata("desc_only.bash", script)
		if description != "Just a description." {
			t.Errorf("expected 'Just a description.', got %q", description)
		}
		if len(params) != 0 {
			t.Errorf("expected 0 params, got %d", len(params))
		}
		if err != nil {
			t.Error(err)
		}
		if len(requiredParamNames) != 0 {
			t.Errorf("expected 0 required params, got %d", len(requiredParamNames))
		}
		if len(features) != 0 {
			t.Errorf("expected 0 features, got %d", len(features))
		}
	})
}

func TestFeatureEnv(t *testing.T) {
	// TODO: the feature "env:FOO" requires that FOO is present, but might be in a toolbox/bucket/.env file!
	t.Run("should-handle-env-feature-missing", func(t *testing.T) {
		script := `
# Description: Just a description.
# Feature: env:SOMEFOOVARIABLE
`
		_, _, _, _, err := parsePythonMetadata("desc_only.bash", script)
		if !errors.Is(err, ErrFeatureEnv) {
			t.Fatal("wanted ErrFeatureEnv")
		}
	})
	t.Run("should-handle-env-feature-present", func(t *testing.T) {
		script := `
# Description: Just a description.
# Feature: env:PATH
`
		description, params, requiredParamNames, features, err := parsePythonMetadata("desc_only.bash", script)
		if description != "Just a description." {
			t.Errorf("expected 'Just a description.', got %q", description)
		}
		if len(params) != 0 {
			t.Errorf("expected 0 params, got %d", len(params))
		}
		if err != nil {
			t.Error(err)
		}
		if len(requiredParamNames) != 0 {
			t.Errorf("expected 0 required params, got %d", len(requiredParamNames))
		}
		if len(features) != 1 {
			t.Errorf("expected 1 feature, got %d", len(features))
			return
		}
		if features[0].Name != "env" {
			t.Errorf("expected feature 'env', got %q", features[0].Name)
		}
		if features[0].Args != "PATH" {
			t.Errorf("expected feature arg 'PATH', got %q", features[0].Args)
		}
	})
}

func TestFeaturePath(t *testing.T) {
	t.Run("should-handle-path-present", func(t *testing.T) {
		scriptMake := `
# Description: Just a description.
# Feature: path:make,go
`
		var err error
		_, _, _, _, err = parsePythonMetadata("build.bash", scriptMake)
		if err != nil {
			t.Error(err)
		}
	})
	t.Run("should-handle-path-missing", func(t *testing.T) {
		scriptMakeV42 := `
# Description: This should fail as there is no makeV42 in PATH.
# Feature: path:makeV42,foo
`

		var err error
		_, _, _, _, err = parsePythonMetadata("build42.bash", scriptMakeV42)
		if err == nil {
			t.Error("expected error, got nil")
		}
	})
}
