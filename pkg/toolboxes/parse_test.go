package toolboxes

import (
	"log/slog"
	"slices"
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
