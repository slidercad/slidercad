package main

import (
	"encoding/json"
	"fmt"

	"github.com/slidercad/slidercad/internal/presets"
)

// presetStoreFlag makes the command write a preset for the Python that it runs, so that internal/presets
// stays the only code that writes preset files. It is not for users.
const presetStoreFlag = "--internal-preset-store"

// presetStoreRequest is what slidercad_cli/preset_store.py sends on stdin. Its paths are absolute.
type presetStoreRequest struct {
	Op string `json:"op"` // "save" or "downgrade_base_verification"

	// For "save".
	ModelID     string       `json:"model_id"`
	ModelDir    string       `json:"model_dir"`
	UserRoot    string       `json:"user_root"`
	LibraryOnly bool         `json:"library_only"`
	Key         string       `json:"key"`
	Scope       string       `json:"scope"`
	Label       *string      `json:"label"`
	Description *string      `json:"description"`
	Values      presetValues `json:"values"`

	// For "downgrade_base_verification": the model's file.
	PyPath string `json:"py_path"`
}

// presetValues is presets.Values as JSON.
type presetValues struct {
	FullSnapshot     bool              `json:"full_snapshot"`
	Params           map[string]any    `json:"params"`
	Baseline         map[string]any    `json:"baseline"`
	SchemaShape      map[string]any    `json:"schema_shape"`
	ComponentPresets map[string]string `json:"component_presets"`
}

// presetStoreResponse is the answer on stdout.
type presetStoreResponse struct {
	OK     bool                `json:"ok"`
	Error  string              `json:"error,omitempty"`
	Result *presets.SaveResult `json:"result,omitempty"`
	// VerificationReset answers "downgrade_base_verification". A save has its own in Result.
	VerificationReset bool `json:"verification_reset,omitempty"`
}

// runPresetStore carries out the request on stdin, and returns the exit code: 0 when it did, else 1.
func (l launcher) runPresetStore() int {
	var req presetStoreRequest
	var resp presetStoreResponse
	err := json.NewDecoder(l.stdin).Decode(&req)
	if err != nil {
		err = fmt.Errorf("cannot read the request: %w", err)
	} else {
		resp, err = req.carryOut()
	}
	if err != nil {
		resp = presetStoreResponse{Error: err.Error()}
	}
	resp.OK = err == nil
	if err := json.NewEncoder(l.stdout).Encode(resp); err != nil {
		fmt.Fprintf(l.stderr, "slidercad-cli: %v\n", err)
		return 1
	}
	if !resp.OK {
		return 1
	}
	return 0
}

func (r presetStoreRequest) carryOut() (presetStoreResponse, error) {
	switch r.Op {
	case "save":
		result, err := presets.Save(r.ModelID, r.ModelDir, presets.SaveOptions{
			Key:         r.Key,
			Scope:       r.Scope,
			Label:       r.Label,
			Description: r.Description,
			Values: presets.Values{
				FullSnapshot:     r.Values.FullSnapshot,
				CurrentParams:    r.Values.Params,
				Baseline:         r.Values.Baseline,
				SchemaShape:      r.Values.SchemaShape,
				ComponentPresets: r.Values.ComponentPresets,
			},
			UserRoot:    r.UserRoot,
			LibraryOnly: r.LibraryOnly,
		})
		return presetStoreResponse{Result: &result}, err
	case "downgrade_base_verification":
		reset, err := presets.DowngradeBaseVerificationForFile(r.PyPath)
		return presetStoreResponse{VerificationReset: reset}, err
	default:
		return presetStoreResponse{}, fmt.Errorf("unknown operation %q", r.Op)
	}
}
