package kubernetes_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/google/uuid"
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/config"
)

const (
	clustersPath = "/v2/kubernetes/clusters"
	clusterQuery = clustersPath + "/cluster?name=c-123"
	clusterJSON  = `{"metadata":{"name":"c-123","annotations":{"hyperbolic.ai/display-name":"Training v2"}},"spec":{"controlPlane":{},"pools":[{"name":"p-123","nodeCount":2,"gpu":{"type":"h100","count":8}}]},"status":{"phase":"Running","pools":[{"name":"p-123","readyNodes":1}],"conditions":[{"type":"Ready","status":"True","message":"Cluster ready","lastTransitionTime":"2025-01-31T12:00:00Z"}]}}`
)

func configure(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIURL, "")
	t.Setenv(config.EnvAPIKey, "fixture-key")
}

func execute(root *naja.Command, stdin io.Reader, args ...string) (string, string, error) {
	var out, diagnostics bytes.Buffer
	root.SetArgs(append([]string{"kubernetes"}, args...))
	root.SetIn(stdin)
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	err := root.Execute()
	return out.String(), diagnostics.String(), err
}

func run(url string, args ...string) (string, string, error) {
	return execute(cmd.NewRootCmd(), strings.NewReader(""), append(args, "--api-url", url)...)
}

func checkRequest(t *testing.T, r *http.Request, method, uri string) {
	t.Helper()
	if r.Method != method || r.URL.RequestURI() != uri || r.Header.Get("Authorization") != "Bearer fixture-key" ||
		!strings.HasPrefix(r.UserAgent(), "hyperbolic-cli hyperbolic-go/") {
		t.Errorf("unexpected method, URI or headers for %s %s", r.Method, r.URL.RequestURI())
	}
}

func contains(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, text := range want {
		if !strings.Contains(out, text) {
			t.Errorf("output %q does not contain %q", out, text)
		}
	}
}

func sameJSON(t *testing.T, got, want string) {
	t.Helper()
	var a, b any
	if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal([]byte(want), &b) != nil || !reflect.DeepEqual(a, b) {
		t.Errorf("JSON = %s; want %s", got, want)
	}
}

func TestKubernetesReadCommands(t *testing.T) {
	for _, tc := range []struct {
		args          []string
		uri, response string
		text          []string
	}{
		{[]string{"ls"}, clustersPath, `[{"name":"c-123","displayName":"Training\u001b","phase":"Running","operational":true,"scaling":true,"ready":true,"terminating":false,"desiredGpuCount":16,"desiredWorkerNodes":2,"controlPlaneReplicas":3,"controlPlaneNodes":null,"workers":{"ready":1,"desired":2},"pools":[]}]`, []string{"c-123", "Training", "Scaling", "1/2", "16"}},
		{[]string{"show", "c-123"}, clusterQuery, `{"owner":null,` + clusterJSON[1:], []string{"c-123", "p-123", "Training v2", "h100", "1/2", "Ready", "Cluster ready"}},
		{[]string{"gpu-offers"}, "/v2/kubernetes/gpu-offers", `[{"id":"offer","gpuType":"H100","canonicalGpuType":"h100","connection":"SXM","formFactor":"SXM","memory":"80GB","machine":"bare-metal","gpusPerNode":8,"inStock":16,"maxNodes":2,"pricePerGpuHour":1.65,"region":"us-central-1"}]`, []string{"h100", "us-central-1", "1.65", "USD/GPU-HOUR"}},
		{[]string{"options"}, "/v2/kubernetes/options", `{"kubernetesVersions":{"default":"v1.35.12","supportedMinors":["1.35"]},"addOns":[{"name":"metrics-server","version":"1.0.0","default":true,"description":"Metrics"}]}`, []string{"v1.35.12", "1.35", "metrics-server", "yes"}},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			configure(t)
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				checkRequest(t, r, http.MethodGet, tc.uri)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer srv.Close()
			out, _, err := run(srv.URL, tc.args...)
			if err != nil || strings.ContainsRune(out, '\x1b') {
				t.Fatalf("text output = %q, %v", out, err)
			}
			contains(t, out, tc.text...)
			out, _, err = run(srv.URL, append(tc.args, "--json")...)
			if err != nil || calls.Load() != 2 {
				t.Fatalf("JSON error = %v, requests = %d", err, calls.Load())
			}
			sameJSON(t, out, tc.response)
		})
	}
}

func TestKubernetesKubeconfig(t *testing.T) {
	configure(t)
	const yaml = "apiVersion: v1\nkind: Config\n"
	for _, tc := range []struct {
		name, body, output, wantError string
		status                        int
		json                          bool
	}{
		{"yaml", `{"kubeconfig":"apiVersion: v1\nkind: Config\n"}`, yaml, "", 200, false},
		{"pending yaml", `{"kubeconfig":null}`, "", "not ready", 200, false},
		{"pending JSON", `{"kubeconfig":null}`, "{\n  \"kubeconfig\": null\n}\n", "", 200, true},
		{"no SSO", `{"code":"PRECONDITION_FAILED","message":"No SSO"}`, "", "does not support downloadable SSO kubeconfig", 412, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkRequest(t, r, http.MethodGet, clustersPath+"/kubeconfig?name=c-123")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			args := []string{"kubeconfig", "c-123"}
			if tc.json {
				args = append(args, "--json")
			}
			out, _, err := run(srv.URL, args...)
			if out != tc.output || (tc.wantError == "" && err != nil) ||
				(tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError))) ||
				(tc.status >= 400 && hyperbolic.StatusCode(err) != tc.status) {
				t.Errorf("output = %q, error = %v", out, err)
			}
		})
	}
}

func TestKubernetesCreateRecovery(t *testing.T) {
	configure(t)
	requests := make(chan string, 2)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkRequest(t, r, http.MethodPost, clustersPath)
		body, _ := io.ReadAll(r.Body)
		select {
		case requests <- string(body):
		default:
			t.Error("unexpected create request")
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, clusterJSON)
	}))
	defer srv.Close()
	args := []string{"create", "training", "--gpu", "h100", "--gpus-per-node", "8", "--nodes", "2", "--region", "us-central-1",
		"--pool-label", "gpu-workers", "--kubernetes-version", "v1.35.12", "--add-ons", "metrics-server, gpu-operator",
		"--local-disk", "topolvm", "--usage-intent", "training", "--yes"}
	out, diagnostics, err := run(srv.URL, args...)
	if out != "" || hyperbolic.StatusCode(err) != 503 || calls.Load() != 1 {
		t.Fatalf("first create: %q, %q, %v, calls = %d", out, diagnostics, err, calls.Load())
	}
	first := <-requests
	var params hyperbolic.CreateKubernetesClusterParams
	if err := json.Unmarshal([]byte(first), &params); err != nil || params.RequestID == uuid.Nil {
		t.Fatalf("invalid generated request ID in %q: %v", first, err)
	}
	id := params.RequestID.String()
	contains(t, diagnostics, "request ID: "+id)
	contains(t, err.Error(), "--request-id "+id, "same arguments and API")
	sameJSON(t, first, fmt.Sprintf(`{"requestId":%q,"name":"training","pool":{"name":"gpu-workers","nodeCount":2,"region":"us-central-1","gpu":{"type":"h100","count":8}},"kubernetesVersion":"v1.35.12","addOns":["metrics-server","gpu-operator"],"localDisk":"topolvm","usageIntent":"training"}`, id))
	out, diagnostics, err = run(srv.URL, append(args, "--request-id", id)...)
	if err != nil || out != "c-123\n" || calls.Load() != 2 {
		t.Fatalf("retry: %q, %q, %v, calls = %d", out, diagnostics, err, calls.Load())
	}
	if second := <-requests; first != second {
		t.Errorf("retry changed request body: %s vs %s", first, second)
	}
}

func TestKubernetesWrites(t *testing.T) {
	for _, tc := range []struct {
		args                 []string
		path, body, response string
		getFirst             bool
		status               int
		text                 string
	}{
		{[]string{"rename", "c-123", ""}, "/rename", `{"name":"c-123","displayName":""}`, clusterJSON, false, 200, "cleared"},
		{[]string{"delete", "c-123", "--yes"}, "/delete", `{"name":"c-123"}`, `{"cleanupPending":true}`, false, 200, "Cleanup is still pending"},
		{[]string{"scale", "c-123", "p-123", "--nodes", "3", "--yes"}, "/pools/scale", `{"name":"c-123","poolName":"p-123","nodeCount":3,"expectedNodeCount":2}`, `{"resized":true,` + clusterJSON[1:], true, 200, "Scale request accepted"},
		{[]string{"scale", "c-123", "p-123", "--nodes", "1", "--expected-nodes", "2", "--cancel", "--yes"}, "/pools/scale", `{"name":"c-123","poolName":"p-123","nodeCount":1,"expectedNodeCount":2,"cancel":true}`, `{"resized":true,` + clusterJSON[1:], false, 200, "Scale request accepted"},
		{[]string{"scale", "c-123", "p-123", "--nodes", "2", "--expected-nodes", "2", "--yes"}, "/pools/scale", `{"name":"c-123","poolName":"p-123","nodeCount":2,"expectedNodeCount":2}`, `{"resized":false,` + clusterJSON[1:], false, 200, "already set to 2 workers"},
		{[]string{"scale", "c-123", "p-123", "--nodes", "3", "--yes"}, "/pools/scale", `{"name":"c-123","poolName":"p-123","nodeCount":3,"expectedNodeCount":2}`, `{"code":"CONFLICT"}`, true, 409, "review the current count"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			configure(t)
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if n := calls.Add(1); tc.getFirst && n == 1 {
					checkRequest(t, r, http.MethodGet, clusterQuery)
					_, _ = io.WriteString(w, `{"owner":null,`+clusterJSON[1:])
					return
				}
				checkRequest(t, r, http.MethodPost, clustersPath+tc.path)
				body, _ := io.ReadAll(r.Body)
				sameJSON(t, string(body), tc.body)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer srv.Close()
			out, _, err := run(srv.URL, tc.args...)
			if tc.status != 200 {
				if hyperbolic.StatusCode(err) != tc.status || out != "" {
					t.Fatalf("output = %q, error = %v", out, err)
				}
				contains(t, err.Error(), tc.text)
			} else {
				if err != nil {
					t.Fatal(err)
				}
				contains(t, out, tc.text)
			}
			want := int32(1)
			if tc.getFirst {
				want++
			}
			if calls.Load() != want {
				t.Errorf("requests = %d, want %d", calls.Load(), want)
			}
		})
	}
}

func TestKubernetesScaleUnknownPoolDoesNotPost(t *testing.T) {
	configure(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		checkRequest(t, r, http.MethodGet, clusterQuery)
		_, _ = io.WriteString(w, `{"owner":null,`+clusterJSON[1:])
	}))
	defer srv.Close()
	out, _, err := run(srv.URL, "scale", "c-123", "missing-pool", "--nodes", "3", "--yes")
	if err == nil || !strings.Contains(err.Error(), `node group "missing-pool" not found`) || out != "" || calls.Load() != 1 {
		t.Fatalf("missing group: output = %q, error = %v, requests = %d", out, err, calls.Load())
	}
}

type countingReader struct{ reads int }

func (r *countingReader) Read([]byte) (int, error) { r.reads++; return 0, io.EOF }

func TestKubernetesRejectsUnsafeURLBeforeRequestsOrStdin(t *testing.T) {
	configure(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer srv.Close()
	t.Setenv(config.EnvAPIURL, srv.URL)
	for _, args := range [][]string{
		{"ls"}, {"show", "c-123"}, {"options"}, {"gpu-offers"}, {"kubeconfig", "c-123"}, {"rename", "c-123", "training"},
		{"create", "training", "--gpu", "h100", "--gpus-per-node", "8", "--nodes", "2"},
		{"delete", "c-123"}, {"scale", "c-123", "p-123", "--nodes", "2"},
	} {
		t.Run(args[0], func(t *testing.T) {
			stdin := &countingReader{}
			out, _, err := execute(cmd.NewRootCmd(), stdin, append(args, "--api-url", "http://remote.example.com")...)
			if err == nil || !strings.Contains(err.Error(), "refusing plaintext") || out != "" || requests.Load() != 0 || stdin.reads != 0 {
				t.Fatalf("unsafe URL: output %q, err %v, requests %d, stdin reads %d", out, err, requests.Load(), stdin.reads)
			}
		})
	}
}

func TestKubernetesConfirmationDoesNotLeakAcrossInvocations(t *testing.T) {
	configure(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		checkRequest(t, r, http.MethodPost, clustersPath+"/delete")
		_, _ = io.WriteString(w, `{"cleanupPending":false}`)
	}))
	defer srv.Close()
	root := cmd.NewRootCmd()
	for i, flags := range [][]string{{"--yes", "--help"}, {"--yes", "--bad-flag"}, {"--yes", "--json"}} {
		_, _, err := execute(root, strings.NewReader(""), append([]string{"delete", "c-123", "--api-url", srv.URL}, flags...)...)
		if (i == 1) != (err != nil) {
			t.Fatalf("delete %v: %v", flags, err)
		}
		out, _, err := execute(root, strings.NewReader(""), "delete", "c-123", "--api-url", srv.URL, "--json")
		if err == nil || !strings.Contains(err.Error(), "confirmation required") || out != "" {
			t.Fatalf("unconfirmed delete after %v: %q, %v", flags, out, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("delete calls = %d, want 1", calls.Load())
	}
}
