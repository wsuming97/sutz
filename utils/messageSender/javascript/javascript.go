package javascript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/utils/messageSender/factory"
)

const defaultJSExecTimeout = 30 * time.Second

type JavaScriptSender struct {
	Addition
	// ExecTimeout overrides the default 30s script execution timeout when > 0 (useful in tests).
	ExecTimeout time.Duration

	mu          sync.RWMutex
	program     *goja.Program
	noopProgram *goja.Program
}

type jsExecRuntime struct {
	vm          *goja.Runtime
	noopProgram *goja.Program
	callbacks   chan func()
	done        chan struct{}
	ctx         context.Context
	allowPriv   bool
}

func (r *jsExecRuntime) enqueue(fn func()) {
	select {
	case r.callbacks <- fn:
	case <-r.done:
	case <-r.ctx.Done():
	}
}

func (r *jsExecRuntime) runMicrotasks() {
	if r.noopProgram != nil {
		_, _ = r.vm.RunProgram(r.noopProgram)
		return
	}
	_, _ = r.vm.RunString("void 0")
}

func (j *JavaScriptSender) GetName() string {
	return "Javascript"
}

func (j *JavaScriptSender) GetConfiguration() factory.Configuration {
	return &j.Addition
}

func (j *JavaScriptSender) execTimeout() time.Duration {
	if j.ExecTimeout > 0 {
		return j.ExecTimeout
	}
	return defaultJSExecTimeout
}

func allowPrivateNetworkForJS() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("KOMARI_JS_ALLOW_PRIVATE_NET")), "true")
}

func (j *JavaScriptSender) Init() error {
	if strings.TrimSpace(j.Addition.Script) == "" {
		return errors.New("JavaScript script is empty")
	}

	// Pre-compile script and no-op program once; validate syntax & sendMessage existence in a short-lived VM.
	prog, err := goja.Compile("notification.js", j.Addition.Script, false)
	if err != nil {
		return fmt.Errorf("failed to compile JavaScript script: %w", err)
	}
	noopProg, _ := goja.Compile("noop.js", "void 0", false)

	ctx, cancel := context.WithTimeout(context.Background(), j.execTimeout())
	defer cancel()

	rt, err := j.newRuntime(ctx, prog, noopProg)
	if err != nil {
		return err
	}
	defer close(rt.done)

	sendMessage := rt.vm.Get("sendMessage")
	if sendMessage == nil || goja.IsUndefined(sendMessage) {
		return errors.New("sendMessage function not defined in script")
	}
	if _, ok := goja.AssertFunction(sendMessage); !ok {
		return errors.New("sendMessage is not a function")
	}

	j.mu.Lock()
	j.program = prog
	j.noopProgram = noopProg
	j.mu.Unlock()
	return nil
}

func (j *JavaScriptSender) Destroy() error {
	j.mu.Lock()
	j.program = nil
	j.noopProgram = nil
	j.mu.Unlock()
	return nil
}

func (j *JavaScriptSender) newRuntime(ctx context.Context, prog, noopProg *goja.Program) (*jsExecRuntime, error) {
	vm := goja.New()
	rt := &jsExecRuntime{
		vm:          vm,
		noopProgram: noopProg,
		callbacks:   make(chan func(), 64),
		done:        make(chan struct{}),
		ctx:         ctx,
		allowPriv:   allowPrivateNetworkForJS(),
	}

	// Do NOT enable require.Registry (prevents local filesystem reads via require()).
	rt.setupGlobals()

	// Watchdog interrupts infinite loops cleanly on context timeout/cancellation.
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt("JavaScript execution timeout")
		case <-rt.done:
		}
	}()

	if _, err := vm.RunProgram(prog); err != nil {
		close(rt.done)
		return nil, fmt.Errorf("failed to load JavaScript script: %w", err)
	}
	return rt, nil
}

func (j *JavaScriptSender) ensureCompiled() (*goja.Program, *goja.Program, error) {
	j.mu.RLock()
	prog := j.program
	noop := j.noopProgram
	j.mu.RUnlock()
	if prog != nil {
		return prog, noop, nil
	}
	if err := j.Init(); err != nil {
		return nil, nil, err
	}
	j.mu.RLock()
	prog = j.program
	noop = j.noopProgram
	j.mu.RUnlock()
	return prog, noop, nil
}

func (j *JavaScriptSender) runFunction(fnName string, argsBuilder func(vm *goja.Runtime) []goja.Value) error {
	prog, noop, err := j.ensureCompiled()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), j.execTimeout())
	defer cancel()

	rt, err := j.newRuntime(ctx, prog, noop)
	if err != nil {
		return err
	}
	defer close(rt.done)

	fnVal := rt.vm.Get(fnName)
	fn, ok := goja.AssertFunction(fnVal)
	if !ok {
		return fmt.Errorf("%s is not a callable function", fnName)
	}

	var result goja.Value
	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("JavaScript panic: %v", r)
			}
		}()
		result, err = fn(goja.Undefined(), argsBuilder(rt.vm)...)
	}()
	if err != nil {
		var interrupted *goja.InterruptedError
		if errors.As(err, &interrupted) || ctx.Err() != nil {
			return errors.New("JavaScript execution timeout")
		}
		return fmt.Errorf("JavaScript error: %w", err)
	}

	// Single-goroutine event loop for Promise resolution (zero concurrent access to rt.vm).
	if promise, ok := result.Export().(*goja.Promise); ok {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()

		for {
			rt.runMicrotasks()
			switch promise.State() {
			case goja.PromiseStateFulfilled:
				if !promise.Result().ToBoolean() {
					return fmt.Errorf("%s returned false", fnName)
				}
				return nil
			case goja.PromiseStateRejected:
				return fmt.Errorf("Promise rejected: %v", promise.Result())
			}

			select {
			case cb := <-rt.callbacks:
				func() {
					defer func() {
						_ = recover()
					}()
					cb()
				}()
			case <-ticker.C:
			case <-ctx.Done():
				return errors.New("JavaScript execution timeout")
			}
		}
	}

	if result.ToBoolean() {
		return nil
	}
	return fmt.Errorf("%s returned false", fnName)
}

func (j *JavaScriptSender) SendTextMessage(message, title string) error {
	return j.runFunction("sendMessage", func(vm *goja.Runtime) []goja.Value {
		return []goja.Value{vm.ToValue(message), vm.ToValue(title)}
	})
}

func (j *JavaScriptSender) SendEvent(event models.EventMessage) error {
	prog, noop, err := j.ensureCompiled()
	if err != nil {
		return err
	}

	// Check if sendEvent is defined in a quick probe or fall back to SendTextMessage.
	ctx, cancel := context.WithTimeout(context.Background(), j.execTimeout())
	defer cancel()

	rt, err := j.newRuntime(ctx, prog, noop)
	if err != nil {
		return err
	}
	sendEventVal := rt.vm.Get("sendEvent")
	_, hasSendEvent := goja.AssertFunction(sendEventVal)
	close(rt.done)

	if !hasSendEvent {
		return j.fallbackToTextMessage(event)
	}

	eventJSON, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to marshal event: %w", err)
	}
	var eventMap map[string]interface{}
	if err := json.Unmarshal(eventJSON, &eventMap); err != nil {
		return fmt.Errorf("failed to unmarshal event: %w", err)
	}

	return j.runFunction("sendEvent", func(vm *goja.Runtime) []goja.Value {
		return []goja.Value{vm.ToValue(eventMap)}
	})
}

func (j *JavaScriptSender) fallbackToTextMessage(event models.EventMessage) error {
	message := fmt.Sprintf("%s%s%s\nEvent: %s\nMessage: %s\nTime: %s",
		event.Emoji, event.Emoji, event.Emoji,
		event.Event,
		event.Message,
		event.Time.Format(time.RFC3339))

	if len(event.Clients) > 0 {
		clientNames := make([]string, 0, len(event.Clients))
		for _, c := range event.Clients {
			name := c.Name
			if name == "" {
				name = c.UUID
			}
			clientNames = append(clientNames, name)
		}
		message = fmt.Sprintf("%s%s%s\nEvent: %s\nClients: %s\nMessage: %s\nTime: %s",
			event.Emoji, event.Emoji, event.Emoji,
			event.Event,
			clientNames,
			event.Message,
			event.Time.Format(time.RFC3339))
	}

	return j.SendTextMessage(message, event.Event)
}

func (r *jsExecRuntime) setupGlobals() {
	console := r.vm.NewObject()
	_ = console.Set("log", func(call goja.FunctionCall) goja.Value {
		var args []interface{}
		for _, arg := range call.Arguments {
			args = append(args, arg.Export())
		}
		fmt.Println(args...)
		return goja.Undefined()
	})
	_ = console.Set("error", func(call goja.FunctionCall) goja.Value {
		fmt.Print("Error: ")
		for i, arg := range call.Arguments {
			if i > 0 {
				fmt.Print(" ")
			}
			fmt.Print(arg.Export())
		}
		fmt.Println()
		return goja.Undefined()
	})
	_ = r.vm.Set("console", console)
	_ = r.vm.Set("fetch", r.createFetchFunction())
	_ = r.vm.Set("XMLHttpRequest", r.createXHRConstructor())

	_ = r.vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return goja.Undefined()
		}
		callback := call.Argument(0)
		var delay int64
		if len(call.Arguments) > 1 {
			delay = call.Argument(1).ToInteger()
			if delay < 0 {
				delay = 0
			}
			if delay > 30000 {
				delay = 30000
			}
		}
		fn, ok := goja.AssertFunction(callback)
		if !ok {
			return goja.Undefined()
		}
		go func() {
			timer := time.NewTimer(time.Duration(delay) * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
				r.enqueue(func() {
					_, _ = fn(goja.Undefined())
				})
			case <-r.done:
			case <-r.ctx.Done():
			}
		}()
		return goja.Undefined()
	})
}

func init() {
	factory.RegisterMessageSender(func() factory.IMessageSender {
		return &JavaScriptSender{}
	})
}

var _ factory.IMessageSender = (*JavaScriptSender)(nil)
