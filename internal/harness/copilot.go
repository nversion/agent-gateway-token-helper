package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
	"github.com/nversion/agent-gateway-token-helper/internal/jsonedit"
)

// copilotGroup is a provider group in VS Code's chatLanguageModels.json.
type copilotGroup struct {
	Name    string         `json:"name"`
	Vendor  string         `json:"vendor"`
	APIType string         `json:"apiType"`
	Models  []copilotModel `json:"models"`
}

type copilotModel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Tools     bool   `json:"toolCalling"`
	Vision    bool   `json:"vision"`
	MaxInput  int    `json:"maxInputTokens"`
	MaxOutput int    `json:"maxOutputTokens"`
	// The key goes here because VS Code reads apiKey only as a reference to
	// its own secret storage.
	Headers map[string]string `json:"requestHeaders"`
}

const copilotName, copilotVendor = "Agent Gateway", "customendpoint"

func isCopilotGroup(raw json.RawMessage) bool {
	var g copilotGroup
	return json.Unmarshal(raw, &g) == nil && g.Name == copilotName && g.Vendor == copilotVendor
}

// copilotAPI is the API format for a model. Copilot sends sampling parameters
// with chat-completions that newer Claude models refuse.
func copilotAPI(model string) string {
	if strings.HasPrefix(model, "claude") {
		return "messages"
	}
	return "chat-completions"
}

func copilotSet(o Options, key string, data []byte) ([]byte, error) {
	return jsonedit.SetElement(data, copilotGroup{
		Name: copilotName, Vendor: copilotVendor, APIType: copilotAPI(o.CopilotModel),
		Models: []copilotModel{{
			ID: o.CopilotModel, Name: o.CopilotModel + " (gateway)", URL: o.ProxyURL,
			Tools: true, Vision: true, MaxInput: 200000, MaxOutput: 64000,
			Headers: map[string]string{"x-api-key": key},
		}},
	}, isCopilotGroup)
}

func planCopilot(o Options) ([]change.Change, error) {
	// Where VS Code keeps the user folder on all three systems.
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	e := &change.Edit{
		Path:    filepath.Join(dir, "Code", "User", "chatLanguageModels.json"),
		Private: true,
		Unset:   func(old []byte) ([]byte, error) { return jsonedit.DeleteElements(old, isCopilotGroup) },
	}
	if !o.Remove {
		if o.CopilotModel == "" {
			return nil, Unsupported("name the model with --copilot-model, as the gateway knows it")
		}
		e.Set = func(old []byte) ([]byte, error) {
			key, err := o.key()
			if err != nil {
				return nil, err
			}
			return copilotSet(o, key, old)
		}
		shown, err := copilotSet(o, hiddenKey, nil)
		if err != nil {
			return nil, err
		}
		e.Shown = string(shown)
	}
	return []change.Change{e}, nil
}
