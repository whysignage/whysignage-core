package matchday

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
)

//go:embed rules.generated.js
var source string

type Engine struct {
	program *goja.Program
}

const stateLimit = 64 << 10
const commandLimit = 4 << 10

type InvalidCommand struct{ Text string }

func (e InvalidCommand) Error() string { return e.Text }

func NewEngine() (*Engine, error) {
	p, err := goja.Compile("matchday-rules", source, true)
	if err != nil {
		return nil, fmt.Errorf("compile Matchday rules: %w", err)
	}
	return &Engine{program: p}, nil
}

func objectWithin(raw json.RawMessage, max int) bool {
	s := strings.TrimSpace(string(raw))
	if len(s) < 2 || len(s) > max || s[0] != '{' || !json.Valid([]byte(s)) {
		return false
	}
	d := json.NewDecoder(strings.NewReader(s))
	depth := 0
	for d.More() || depth > 0 {
		token, err := d.Token()
		if err != nil {
			return false
		}
		if x, ok := token.(json.Delim); ok {
			switch x {
			case '{', '[':
				depth++
				if depth > 16 {
					return false
				}
			case '}', ']':
				depth--
			}
		}
	}
	return true
}

// execute runs a fixed build-time ruleset with no filesystem, network or host calls.
// Request content is passed as JSON data; it is not compiled or evaluated as JavaScript.
func (e *Engine) execute(ctx context.Context, mode string, state, cmd json.RawMessage, now time.Time) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("Matchday rule budget exceeded") })
	defer stop()

	fn, err := vm.RunProgram(e.program)
	if err != nil {
		return nil, fmt.Errorf("initialize Matchday: %w", err)
	}
	call, ok := goja.AssertFunction(fn)
	if !ok {
		return nil, errors.New("invalid Matchday entry point")
	}
	val, err := call(goja.Undefined(), vm.ToValue(mode), vm.ToValue(string(state)), vm.ToValue(string(cmd)), vm.ToValue(now.UnixMilli()))
	if err != nil {
		return nil, fmt.Errorf("execute Matchday: %w", err)
	}
	var out struct {
		Value   json.RawMessage `json:"value"`
		Invalid string          `json:"invalid"`
	}
	if err := json.Unmarshal([]byte(val.String()), &out); err != nil {
		return nil, fmt.Errorf("decode Matchday result: %w", err)
	}
	if out.Invalid != "" {
		return nil, InvalidCommand{Text: out.Invalid}
	}
	if !objectWithin(out.Value, stateLimit) {
		return nil, errors.New("invalid Matchday result")
	}
	return out.Value, nil
}

func (e *Engine) New(ctx context.Context, now time.Time) (json.RawMessage, error) {
	return e.execute(ctx, "initial", nil, nil, now)
}

func (e *Engine) View(ctx context.Context, state json.RawMessage, now time.Time) (json.RawMessage, error) {
	if !objectWithin(state, stateLimit) {
		return nil, errors.New("invalid stored Matchday state")
	}
	return e.execute(ctx, "view", state, nil, now)
}

func (e *Engine) Apply(ctx context.Context, state, command json.RawMessage, now time.Time) (json.RawMessage, error) {
	if !objectWithin(command, commandLimit) {
		return nil, InvalidCommand{Text: "Invalid or oversized Matchday command"}
	}
	if !objectWithin(state, stateLimit) {
		return nil, errors.New("invalid stored Matchday state")
	}
	return e.execute(ctx, "transition", state, command, now)
}

func (e *Engine) ApplyGraphics(ctx context.Context, state, theme json.RawMessage, keys map[string]*string, now time.Time) (json.RawMessage, error) {
	if !objectWithin(state, stateLimit) {
		return nil, errors.New("invalid stored Matchday state")
	}
	if !objectWithin(theme, commandLimit) {
		return nil, InvalidCommand{Text: "Invalid theme"}
	}
	raw, err := json.Marshal(struct {
		Theme json.RawMessage    `json:"theme"`
		Logos map[string]*string `json:"logos"`
	}{theme, keys})
	if err != nil {
		return nil, err
	}
	return e.execute(ctx, "graphics", state, raw, now)
}
