package llm

import (
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
)

// DefaultMaxTokens is the room for the output of a Claude request that names none. Thinking counts as output.
const DefaultMaxTokens = 2000

// ClaudeRequest is one request to a Claude model.
type ClaudeRequest struct {
	Purpose   string // the id of the thinker, or a label such as "chat.quick": names the model and goes to the usage log
	System    string // may be empty
	User      string
	Schema    *jsonschema.Schema // the answer must match it
	Model     string             // empty: the model the configuration names for the purpose
	MaxTokens int                // 0: DefaultMaxTokens
	Effort    string             // empty: CHECKY_CLAUDE_EFFORT, else that of the model. The configuration wins over it
	Fake      func() any         // builds the answer of the gateway Fake
}

// OutputLimit returns the room for the output, with the default filled in.
func (r ClaudeRequest) OutputLimit() int {
	if r.MaxTokens == 0 {
		return DefaultMaxTokens
	}
	return r.MaxTokens
}

// Key names the answer to this request: equal requests to the same models have the same key. identity is that of
// the gateway for the purpose.
func (r ClaudeRequest) Key(identity string) (string, error) {
	type claude struct {
		System    string             `json:"system"`
		User      string             `json:"user"`
		Schema    *jsonschema.Schema `json:"schema"`
		Model     string             `json:"model"`
		MaxTokens int                `json:"max_tokens"`
		Effort    string             `json:"effort"`
	}
	return requestKey(struct {
		Identity string `json:"identity"`
		Claude   claude `json:"claude"`
	}{identity, claude{r.System, r.User, r.Schema, r.Model, r.OutputLimit(), r.Effort}})
}

// JevRequest is a set of typed questions about one state.
type JevRequest struct {
	Purpose   string // as in ClaudeRequest
	State     any    // a text, or a value that is sent as JSON
	Questions []Question
	Fake      func() any // builds the answers of the gateway Fake: a map from name to NoulAnswer, ChoiceAnswer or ScoreAnswer
}

// Key names the answer to this request, see ClaudeRequest.Key.
func (r JevRequest) Key(identity string) (string, error) {
	type jev struct {
		State     any       `json:"state"`
		Questions questions `json:"questions"`
	}
	return requestKey(struct {
		Identity string `json:"identity"`
		Jev      jev    `json:"jev"`
	}{identity, jev{r.State, r.Questions}})
}

func requestKey(request any) (string, error) {
	return canon.Hash(request, 40)
}
