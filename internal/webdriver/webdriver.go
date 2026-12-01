// Package webdriver is a minimal W3C WebDriver client for e2e tests.
// It starts a local driver (chromedriver, geckodriver or safaridriver) and talks to it over HTTP.
package webdriver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// Browser describes how to start a WebDriver server and what capabilities to request.
type Browser struct {
	Name         string
	Driver       string // driver executable name
	Args         func(port int) []string
	Capabilities map[string]any
}

var Chrome = Browser{
	Name:   "chrome",
	Driver: "chromedriver",
	Args:   func(port int) []string { return []string{"--port=" + strconv.Itoa(port)} },
	Capabilities: map[string]any{
		"browserName": "chrome",
		"goog:chromeOptions": map[string]any{
			"args": []string{"--headless=new", "--no-sandbox", "--disable-dev-shm-usage", "--window-size=1280,1024"},
		},
	},
}

var Firefox = Browser{
	Name:   "firefox",
	Driver: "geckodriver",
	Args:   func(port int) []string { return []string{"--port", strconv.Itoa(port)} },
	Capabilities: map[string]any{
		"browserName": "firefox",
		"moz:firefoxOptions": map[string]any{
			"args": []string{"-headless", "--width=1280", "--height=1024"},
		},
	},
}

var Safari = Browser{
	Name:   "safari",
	Driver: "safaridriver",
	Args:   func(port int) []string { return []string{"--port", strconv.Itoa(port)} },
	Capabilities: map[string]any{
		"browserName": "safari",
	},
}

var Browsers = []Browser{Chrome, Firefox, Safari}

// Available reports whether the browser's driver is on PATH.
func (b Browser) Available() bool {
	_, err := exec.LookPath(b.Driver)
	return err == nil
}

// Driver is a running WebDriver server process.
type Driver struct {
	browser Browser
	baseURL string
	cmd     *exec.Cmd
}

// Start starts the browser's driver on a free local port and waits until it is ready.
func Start(browser Browser) (*Driver, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(browser.Driver, browser.Args(port)...)
	if os.Getenv("WEBDRIVER_LOG") != "" {
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", browser.Driver, err)
	}
	d := &Driver{browser: browser, baseURL: "http://127.0.0.1:" + strconv.Itoa(port), cmd: cmd}
	if err := d.waitReady(30 * time.Second); err != nil {
		d.Stop()
		return nil, err
	}
	return d, nil
}

func (d *Driver) waitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var status struct {
			Ready bool `json:"ready"`
		}
		if err := request(http.MethodGet, d.baseURL+"/status", nil, &status); err == nil && status.Ready {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("%s was not ready after %s", d.browser.Driver, timeout)
}

func (d *Driver) Stop() {
	if d.cmd.Process != nil {
		_ = d.cmd.Process.Kill()
		_ = d.cmd.Wait()
	}
}

// Session is one browser session.
type Session struct {
	url string
}

func (d *Driver) NewSession() (*Session, error) {
	body := map[string]any{
		"capabilities": map[string]any{"alwaysMatch": d.browser.Capabilities},
	}
	var resp struct {
		SessionID string `json:"sessionId"`
	}
	if err := request(http.MethodPost, d.baseURL+"/session", body, &resp); err != nil {
		return nil, fmt.Errorf("new %s session: %w", d.browser.Name, err)
	}
	return &Session{url: d.baseURL + "/session/" + resp.SessionID}, nil
}

func (s *Session) Quit() error {
	return request(http.MethodDelete, s.url, nil, nil)
}

func (s *Session) Navigate(url string) error {
	return request(http.MethodPost, s.url+"/url", map[string]any{"url": url}, nil)
}

func (s *Session) Title() (string, error) {
	var title string
	err := request(http.MethodGet, s.url+"/title", nil, &title)
	return title, err
}

// Screenshot returns a PNG image of the current page's viewport.
func (s *Session) Screenshot() ([]byte, error) {
	var b64 string
	if err := request(http.MethodGet, s.url+"/screenshot", nil, &b64); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(b64)
}

// ExecuteScript runs a synchronous script in the page and stores its return value in result.
func (s *Session) ExecuteScript(script string, args []any, result any) error {
	if args == nil {
		args = []any{}
	}
	return request(http.MethodPost, s.url+"/execute/sync", map[string]any{"script": script, "args": args}, result)
}

// WaitFor runs a script until it returns true, or fails after the timeout.
func (s *Session) WaitFor(script string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		var ok bool
		err := s.ExecuteScript(script, nil, &ok)
		if err == nil && ok {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("timed out waiting for %q: %w", script, err)
			}
			return fmt.Errorf("timed out waiting for %q", script)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Element is a reference to a DOM element.
type Element struct {
	session *Session
	id      string
}

const elementKey = "element-6066-11e4-a52e-4f735466cecf"

func (s *Session) FindElement(cssSelector string) (*Element, error) {
	var resp map[string]string
	err := request(http.MethodPost, s.url+"/element", map[string]any{"using": "css selector", "value": cssSelector}, &resp)
	if err != nil {
		return nil, fmt.Errorf("find %q: %w", cssSelector, err)
	}
	return &Element{session: s, id: resp[elementKey]}, nil
}

func (e *Element) Text() (string, error) {
	var text string
	err := request(http.MethodGet, e.session.url+"/element/"+e.id+"/text", nil, &text)
	return text, err
}

// SendKeys types text into the element. For <input type=file>, the text is the local file path
// (or several paths separated by newlines).
func (e *Element) SendKeys(text string) error {
	return request(http.MethodPost, e.session.url+"/element/"+e.id+"/value", map[string]any{"text": text}, nil)
}

func (e *Element) Click() error {
	return request(http.MethodPost, e.session.url+"/element/"+e.id+"/click", map[string]any{}, nil)
}

// Error is an error response from the WebDriver server.
type Error struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}

var client = &http.Client{Timeout: 5 * time.Minute}

func request(method, url string, body any, result any) error {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, reqBody)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var envelope struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(respBody, &envelope); err != nil {
		return fmt.Errorf("%s %s: HTTP %d: %s", method, url, resp.StatusCode, respBody)
	}
	if resp.StatusCode != http.StatusOK {
		var wdErr Error
		if err := json.Unmarshal(envelope.Value, &wdErr); err == nil && wdErr.Code != "" {
			return &wdErr
		}
		return fmt.Errorf("%s %s: HTTP %d: %s", method, url, resp.StatusCode, respBody)
	}
	if result != nil {
		return json.Unmarshal(envelope.Value, result)
	}
	return nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("not a TCP address")
	}
	return addr.Port, nil
}
