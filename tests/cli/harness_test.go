package cli_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	binaryFlag = flag.String("cli-binary", "", "Path to a built mailwebhook executable")
	phaseFlag  = flag.Int("cli-phase", 0, "CLI phase under test (0 detects available commands)")
)

// TestMain keeps the shared fallback build available for every test in this package.
func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		if err := os.RemoveAll(buildDir); err != nil {
			_, _ = os.Stderr.WriteString(err.Error() + "\n")
			code = 1
		}
	}
	os.Exit(code)
}

var (
	buildOnce    sync.Once
	buildDir     string
	builtCLI     string
	buildOutput  []byte
	buildFailure error
)

// executable returns the requested binary or builds the actual CLI once.
func executable(t *testing.T) string {
	t.Helper()
	if *binaryFlag != "" {
		path, err := filepath.Abs(*binaryFlag)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	buildOnce.Do(func() {
		buildDir, buildFailure = os.MkdirTemp("", "mailwebhook-cli-test-")
		if buildFailure != nil {
			return
		}
		builtCLI = filepath.Join(buildDir, "mailwebhook")
		if runtime.GOOS == "windows" {
			builtCLI += ".exe"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", builtCLI, "./cmd/mailwebhook")
		cmd.Dir = filepath.Join("..", "..")
		buildOutput, buildFailure = cmd.CombinedOutput()
	})
	if buildFailure != nil {
		t.Fatalf("build mailwebhook: %v\n%s", buildFailure, buildOutput)
	}
	return builtCLI
}

// invocation describes a script-mode run and its explicit inputs.
type invocation struct {
	binary string
	apiURL string
	apiKey string
	cert   string
	env    []string
	input  io.Reader
	args   []string
}

// cliResult keeps output streams separate so tests can enforce their contract.
type cliResult struct {
	exit   int
	stdout string
	stderr string
}

// run executes the real CLI with synthetic credentials and no user configuration.
func (call invocation) run(t *testing.T) cliResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	binary := call.binary
	if binary == "" {
		binary = executable(t)
	}
	cmd := exec.CommandContext(ctx, binary, call.args...)
	cmd.Dir = t.TempDir()
	// Omitting home, proxy, and session settings keeps the subprocess independent
	// of local configuration, keyrings, and proxies.
	cmd.Env = append([]string{
		"MW_API_KEY=" + call.apiKey,
		"MW_API_URL=" + call.apiURL,
		"MW_NO_KEYRING=true",
		"SSL_CERT_FILE=" + call.cert,
		"NO_COLOR=1",
	}, call.env...)
	cmd.Stdin = call.input
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("CLI did not exit in script mode: %s %s", stdout.String(), stderr.String())
	}
	var result cliResult
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run mailwebhook: %v", err)
		}
		result.exit = exit.ExitCode()
	}
	result.stdout, result.stderr = stdout.String(), stderr.String()
	return result
}

// recordedRequest stores request values independently of the HTTP handler.
type recordedRequest struct {
	method  string
	path    string
	query   url.Values
	headers http.Header
	body    string
}

// httpsRecorder records traffic before sending the configured response.
type httpsRecorder struct {
	server   *httptest.Server
	certFile string
	mu       sync.Mutex
	seen     []recordedRequest
}

// newHTTPSRecorder writes a transient trust anchor for the CLI subprocess only.
func newHTTPSRecorder(t *testing.T, respond http.HandlerFunc) *httpsRecorder {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("executable HTTPS fixtures require per-process certificate trust via SSL_CERT_FILE")
	}
	recorder := startHTTPSRecorder(t, nil, respond)
	recorder.certFile = filepath.Join(t.TempDir(), "fixture-ca.pem")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: recorder.server.Certificate().Raw})
	if err := os.WriteFile(recorder.certFile, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	return recorder
}

// startHTTPSRecorder accepts a custom certificate chain for native archive smoke tests.
func startHTTPSRecorder(t *testing.T, tlsConfig *tls.Config, respond http.HandlerFunc) *httpsRecorder {
	t.Helper()
	recorder := &httpsRecorder{}
	recorder.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Errorf("read fixture request body: %v", err)
			return
		}
		record := recordedRequest{
			method: req.Method, path: req.URL.EscapedPath(), query: req.URL.Query(),
			headers: req.Header.Clone(), body: string(body),
		}
		recorder.mu.Lock()
		recorder.seen = append(recorder.seen, record)
		recorder.mu.Unlock()
		respond(w, req)
	}))
	recorder.server.TLS = tlsConfig
	recorder.server.StartTLS()
	t.Cleanup(recorder.server.Close)
	return recorder
}

// requests returns a snapshot in arrival order.
func (recorder *httpsRecorder) requests() []recordedRequest {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return append([]recordedRequest(nil), recorder.seen...)
}

// run calls the executable against this recorder using its per-process trust anchor.
func (recorder *httpsRecorder) run(t *testing.T, key string, args ...string) cliResult {
	t.Helper()
	return invocation{apiURL: recorder.server.URL, apiKey: key, cert: recorder.certFile, args: args}.run(t)
}

// requireGET checks one authenticated, bodyless GET and the exact decoded query.
func requireGET(t *testing.T, requests []recordedRequest, path string, query url.Values) {
	t.Helper()
	if len(requests) != 1 {
		t.Fatalf("want one request to %s, got %d", path, len(requests))
	}
	request := requests[0]
	if request.method != http.MethodGet || request.path != path || request.body != "" || !reflect.DeepEqual(request.query, query) {
		t.Errorf("want bodyless GET %s with query %v, got %s %s with query %v and body %q",
			path, query, request.method, request.path, request.query, request.body)
	}
	if keys := request.headers.Values("X-API-Key"); len(keys) != 1 || keys[0] != fixtureAPIKey {
		t.Error("want exactly one fixture API key on the request")
	}
}

// requireJSONResponse compares the full CLI payload while allowing JSON whitespace and key ordering.
func requireJSONResponse(t *testing.T, result cliResult, fixture string) {
	t.Helper()
	if result.exit != 0 || result.stderr != "" {
		t.Fatalf("want successful JSON response, got %+v", result)
	}
	requireJSONPayload(t, "stdout", result.stdout, fixture)
}

// requireJSONPayload compares JSON values without rounding integers through float64.
func requireJSONPayload(t *testing.T, label, actual, expected string) {
	t.Helper()
	payloads := [2]any{}
	for i, payload := range []string{actual, expected} {
		if !json.Valid([]byte(payload)) {
			t.Fatalf("invalid JSON in %s comparison: %q", label, payload)
		}
		decoder := json.NewDecoder(strings.NewReader(payload))
		decoder.UseNumber()
		if err := decoder.Decode(&payloads[i]); err != nil {
			t.Fatalf("decode %s: %v", label, err)
		}
	}
	if !reflect.DeepEqual(payloads[0], payloads[1]) {
		t.Errorf("%s = %s, want %s", label, actual, expected)
	}
}

// requireMutationRequest verifies the request target, authentication and JSON payload.
func requireMutationRequest(t *testing.T, requests []recordedRequest, method, path, body string) {
	t.Helper()
	if len(requests) != 1 {
		t.Fatalf("want one %s request to %s, got %d", method, path, len(requests))
	}
	req := requests[0]
	if req.method != method || req.path != path || len(req.query) != 0 {
		t.Errorf("want %s %s without a query, got %s %s with query %v", method, path, req.method, req.path, req.query)
	}
	if keys := req.headers.Values("X-API-Key"); len(keys) != 1 || keys[0] != fixtureAPIKey {
		t.Error("want exactly one fixture API key on the request")
	}
	if body == "" {
		if req.body != "" {
			t.Error("expected a bodyless request")
		}
		return
	}
	contentType, _, err := mime.ParseMediaType(req.headers.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		t.Errorf("want application/json request, got %q", req.headers.Get("Content-Type"))
	}
	requireJSONPayload(t, "request body", req.body, body)
}
