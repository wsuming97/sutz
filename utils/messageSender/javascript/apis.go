package javascript

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/komari-monitor/komari/utils/netguard"
)

const maxJSHTTPResponseBytes = 1 << 20 // 1 MiB

func (r *jsExecRuntime) newHTTPClient() *http.Client {
	if r.allowPriv {
		return &http.Client{Timeout: 30 * time.Second}
	}
	return netguard.NewSafeHTTPClient(30*time.Second, 5)
}

func (r *jsExecRuntime) doHTTPRequest(method, rawURL string, headers map[string]string, bodyStr string) (int, string, http.Header, []byte, error) {
	if _, err := netguard.ValidateHTTPURL(rawURL); err != nil {
		return 0, "", nil, nil, err
	}

	var body io.Reader
	if bodyStr != "" {
		body = strings.NewReader(bodyStr)
	}
	req, err := http.NewRequestWithContext(r.ctx, method, rawURL, body)
	if err != nil {
		return 0, "", nil, nil, fmt.Errorf("failed to create request: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	client := r.newHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", nil, nil, fmt.Errorf("fetch failed: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxJSHTTPResponseBytes+1))
	if err != nil {
		return resp.StatusCode, resp.Status, resp.Header, nil, fmt.Errorf("failed to read response: %w", err)
	}
	if len(bodyBytes) > maxJSHTTPResponseBytes {
		return resp.StatusCode, resp.Status, resp.Header, nil, fmt.Errorf("response body exceeds %d bytes limit", maxJSHTTPResponseBytes)
	}
	return resp.StatusCode, resp.Status, resp.Header, bodyBytes, nil
}

// createFetchFunction creates a race-free, SSRF-protected fetch API.
func (r *jsExecRuntime) createFetchFunction() func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("fetch requires at least 1 argument"))
		}

		targetURL := call.Argument(0).String()
		method := "GET"
		headers := make(map[string]string)
		bodyStr := ""

		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			optObj := call.Argument(1).ToObject(r.vm)
			if optObj != nil {
				if m := optObj.Get("method"); m != nil && !goja.IsUndefined(m) {
					method = m.String()
				}
				if h := optObj.Get("headers"); h != nil && !goja.IsUndefined(h) && !goja.IsNull(h) {
					if headersObj := h.ToObject(r.vm); headersObj != nil {
						for _, key := range headersObj.Keys() {
							headers[key] = headersObj.Get(key).String()
						}
					}
				}
				if b := optObj.Get("body"); b != nil && !goja.IsUndefined(b) && !goja.IsNull(b) {
					bodyStr = b.String()
				}
			}
		}

		promise, resolve, reject := r.vm.NewPromise()

		// Perform network I/O off the JS goroutine; mutate JS objects ONLY via r.enqueue.
		go func() {
			statusCode, statusText, respHeaders, bodyBytes, err := r.doHTTPRequest(method, targetURL, headers, bodyStr)
			r.enqueue(func() {
				if err != nil {
					_ = reject(r.vm.ToValue(err.Error()))
					return
				}
				responseObj := r.vm.NewObject()
				_ = responseObj.Set("status", statusCode)
				_ = responseObj.Set("statusText", statusText)
				_ = responseObj.Set("ok", statusCode >= 200 && statusCode < 300)

				headersObj := r.vm.NewObject()
				for key, values := range respHeaders {
					if len(values) > 0 {
						_ = headersObj.Set(key, values[0])
					}
				}
				_ = responseObj.Set("headers", headersObj)

				_ = responseObj.Set("text", func(goja.FunctionCall) goja.Value {
					textPromise, textResolve, _ := r.vm.NewPromise()
					_ = textResolve(r.vm.ToValue(string(bodyBytes)))
					return r.vm.ToValue(textPromise)
				})

				_ = responseObj.Set("json", func(goja.FunctionCall) goja.Value {
					jsonPromise, jsonResolve, jsonReject := r.vm.NewPromise()
					var result interface{}
					if err := json.Unmarshal(bodyBytes, &result); err != nil {
						_ = jsonReject(r.vm.ToValue(fmt.Sprintf("Failed to parse JSON: %v", err)))
					} else {
						_ = jsonResolve(r.vm.ToValue(result))
					}
					return r.vm.ToValue(jsonPromise)
				})

				_ = resolve(responseObj)
			})
		}()

		return r.vm.ToValue(promise)
	}
}

// createXHRConstructor creates an SSRF-protected XMLHttpRequest constructor.
func (r *jsExecRuntime) createXHRConstructor() func(goja.ConstructorCall) *goja.Object {
	return func(call goja.ConstructorCall) *goja.Object {
		xhr := call.This

		var method, targetURL string
		headers := make(map[string]string)
		var requestBody string
		async := true

		_ = xhr.Set("readyState", 0)
		_ = xhr.Set("status", 0)
		_ = xhr.Set("statusText", "")
		_ = xhr.Set("responseText", "")
		_ = xhr.Set("response", "")
		_ = xhr.Set("onreadystatechange", goja.Null())
		_ = xhr.Set("onload", goja.Null())
		_ = xhr.Set("onerror", goja.Null())

		_ = xhr.Set("open", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				panic(r.vm.NewTypeError("open requires at least 2 arguments"))
			}
			method = call.Argument(0).String()
			targetURL = call.Argument(1).String()
			if len(call.Arguments) > 2 {
				async = call.Argument(2).ToBoolean()
			}
			_ = xhr.Set("readyState", 1)
			r.callHandler(xhr, "onreadystatechange")
			return goja.Undefined()
		})

		_ = xhr.Set("setRequestHeader", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 2 {
				panic(r.vm.NewTypeError("setRequestHeader requires 2 arguments"))
			}
			headers[call.Argument(0).String()] = call.Argument(1).String()
			return goja.Undefined()
		})

		_ = xhr.Set("send", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) && !goja.IsNull(call.Argument(0)) {
				requestBody = call.Argument(0).String()
			}

			// Copy headers map so background goroutine never races with JS thread.
			hdrCopy := make(map[string]string, len(headers))
			for k, v := range headers {
				hdrCopy[k] = v
			}
			reqMethod := method
			reqURL := targetURL
			reqBody := requestBody

			applyResult := func(statusCode int, statusText string, bodyBytes []byte, err error) {
				if err != nil {
					_ = xhr.Set("readyState", 4)
					_ = xhr.Set("status", statusCode)
					_ = xhr.Set("statusText", err.Error())
					r.callHandler(xhr, "onerror")
					r.callHandler(xhr, "onreadystatechange")
					return
				}
				_ = xhr.Set("readyState", 4)
				_ = xhr.Set("status", statusCode)
				_ = xhr.Set("statusText", statusText)
				_ = xhr.Set("responseText", string(bodyBytes))
				_ = xhr.Set("response", string(bodyBytes))
				r.callHandler(xhr, "onreadystatechange")
				r.callHandler(xhr, "onload")
			}

			if async {
				go func() {
					statusCode, statusText, _, bodyBytes, err := r.doHTTPRequest(reqMethod, reqURL, hdrCopy, reqBody)
					r.enqueue(func() {
						applyResult(statusCode, statusText, bodyBytes, err)
					})
				}()
			} else {
				statusCode, statusText, _, bodyBytes, err := r.doHTTPRequest(reqMethod, reqURL, hdrCopy, reqBody)
				applyResult(statusCode, statusText, bodyBytes, err)
			}

			return goja.Undefined()
		})

		_ = xhr.Set("getAllResponseHeaders", func(goja.FunctionCall) goja.Value {
			return r.vm.ToValue("")
		})
		_ = xhr.Set("getResponseHeader", func(goja.FunctionCall) goja.Value {
			return goja.Null()
		})

		return nil
	}
}

func (r *jsExecRuntime) callHandler(obj *goja.Object, handlerName string) {
	handler := obj.Get(handlerName)
	if handler != nil && !goja.IsUndefined(handler) && !goja.IsNull(handler) {
		if fn, ok := goja.AssertFunction(handler); ok {
			_, _ = fn(obj)
		}
	}
}
