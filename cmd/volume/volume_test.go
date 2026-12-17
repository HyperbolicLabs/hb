package volume_test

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
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd"
	"github.com/HyperbolicLabs/hb/internal/config"
)

const volumePath = "/v2/on-demand/storage-volumes"

func volumeConfig(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(config.EnvAPIKey, "fixture-key")
	t.Setenv(config.EnvAPIURL, "")
}

type volumeResult struct {
	stdout, stderr string
	err            error
}

func runVolume(cmd *naja.Command, stdin io.Reader, args ...string) volumeResult {
	var stdout, stderr bytes.Buffer
	cmd.SetArgs(append([]string{"volume"}, args...))
	cmd.SetIn(stdin)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	return volumeResult{stdout.String(), stderr.String(), err}
}

func checkVolumeRequest(t *testing.T, r *http.Request, method, path string) {
	t.Helper()
	if r.Method != method || r.URL.RequestURI() != path {
		t.Errorf("request = %s %s; want %s %s", r.Method, r.URL.RequestURI(), method, path)
	}
	if got := r.Header.Get("Authorization"); got != "Bearer fixture-key" {
		t.Errorf("Authorization = %q", got)
	}
	if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "hyperbolic-cli hyperbolic-go/") {
		t.Errorf("User-Agent = %q", got)
	}
}

func checkJSON(t *testing.T, got, want string) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal([]byte(got), &a); err != nil {
		t.Errorf("invalid JSON %q: %v", got, err)
		return
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Errorf("invalid fixture %q: %v", want, err)
		return
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("JSON = %s; want %s", got, want)
	}
}

func checkText(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, text := range want {
		if !strings.Contains(got, text) {
			t.Errorf("%q does not contain %q", got, text)
		}
	}
}

func TestVolumeDeleteIsTheOnlyDeletionVerb(t *testing.T) {
	volumeConfig(t)
	stdin := &confirmationReader{}
	got := runVolume(cmd.NewRootCmd(), stdin)
	if got.err != nil || got.stderr != "" || stdin.reads != 0 {
		t.Fatalf("bare volume: %+v, reads=%d", got, stdin.reads)
	}
	checkText(t, got.stdout, "hb volume", "hb volume ls --json", "delete", "Request permanent deletion")
	if strings.Contains(got.stdout, "terminate") {
		t.Errorf("help advertises the old command: %q", got.stdout)
	}
	got = runVolume(cmd.NewRootCmd(), stdin, "terminate", "vol_1")
	if got.err == nil || !strings.Contains(got.err.Error(), "unknown command") || got.stdout != "" || stdin.reads != 0 {
		t.Fatalf("old command: %+v, reads=%d", got, stdin.reads)
	}
}

func TestVolumeOptionsAndLs(t *testing.T) {
	for _, tc := range []struct {
		name, path, response string
		text                 []string
	}{
		{
			name: "options", path: "/v2/on-demand/storage-volume-options",
			response: `[{"region":"us-central-1","costPerGbHourCents":0.01,"maxSizeInGb":64000}]`,
			text:     []string{"us-central-1", "64000", "0.01", "US CENTS/GB/HOUR"},
		},
		{
			name: "ls", path: volumePath,
			response: `[{"storageVolumeId":"vol_1","userId":"user_1","label":"training-data","region":"us-central-1","sizeInGb":256,"status":"active","virtualIp":"192.0.2.1","costPerHourCents":2.56,"attachedRentalIds":["rent_1"],"createdAt":"2025-01-31T12:00:00Z","orgId":null,"startedAt":null,"updatedAt":null,"terminatedAt":null,"terminationReason":null}]`,
			text:     []string{"vol_1", "training-data", "us-central-1", "SIZE (GB)", "256", "active", "US CENTS/HOUR", "ATTACHED MACHINES", "rent_1"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			volumeConfig(t)
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				checkVolumeRequest(t, r, http.MethodGet, tc.path)
				_, _ = fmt.Fprint(w, tc.response)
			}))
			defer srv.Close()
			for _, output := range []string{"text", "json"} {
				args := []string{tc.name, "--api-url", srv.URL}
				if output == "json" {
					args = append(args, "--json")
				}
				got := runVolume(cmd.NewRootCmd(), strings.NewReader(""), args...)
				if got.err != nil || got.stderr != "" {
					t.Fatalf("%s: %+v", output, got)
				}
				if output == "json" {
					checkJSON(t, got.stdout, tc.response)
				} else {
					checkText(t, got.stdout, tc.text...)
				}
			}
			if got := requests.Load(); got != 2 {
				t.Errorf("sent %d requests; want one per execution", got)
			}
			if tc.name == "ls" {
				got := runVolume(cmd.NewRootCmd(), strings.NewReader(""), "list", "--api-url", srv.URL, "--json")
				if got.err != nil || got.stderr != "" || requests.Load() != 3 {
					t.Fatalf("list alias: %+v after %d requests", got, requests.Load())
				}
				checkJSON(t, got.stdout, tc.response)
			}
		})
	}
}

func TestVolumeMutationsAcknowledgeRequests(t *testing.T) {
	for _, tc := range []struct {
		name, path, body, response string
		args                       []string
		text                       []string
	}{
		{
			name: "create", path: volumePath,
			args:     []string{"create", "--region", "us-central-1", "--size-gb", "256", "--label", "training-data", "--yes"},
			body:     `{"region":"us-central-1","sizeInGb":256,"label":"training-data"}`,
			response: `{"storageVolumeId":"vol_1","region":"us-central-1","sizeInGb":256,"label":"training-data","attachedRentalIds":[],"status":"inactive","message":"Provisioning queued"}`,
			text:     []string{"Create request accepted", "vol_1", "Provisioning queued"},
		},
		{
			name: "resize and label", path: volumePath + "/update",
			args:     []string{"update", "vol_1", "--size-gb", "513", "--label", "renamed", "--yes"},
			body:     `{"storageVolumeId":"vol_1","sizeInGb":513,"label":"renamed"}`,
			response: `{"storageVolumeId":"vol_1","sizeInGb":513,"attachedRentalIds":[],"message":"Update queued"}`,
			text:     []string{"Update request accepted", "vol_1", "Update queued"},
		},
		{
			name: "label only", path: volumePath + "/update",
			args:     []string{"update", "vol_1", "--label", "renamed"},
			body:     `{"storageVolumeId":"vol_1","label":"renamed"}`,
			response: `{"storageVolumeId":"vol_1","sizeInGb":256,"attachedRentalIds":["rent_1"],"message":"Update queued"}`,
			text:     []string{"Update request accepted", "vol_1", "Update queued"},
		},
		{
			name: "attach", path: volumePath + "/attach",
			args:     []string{"attach", "vol_1", "--machine", "rent_1"},
			body:     `{"storageVolumeId":"vol_1","rentalIds":["rent_1"]}`,
			response: `{"storageVolumeId":"vol_1","attachedRentalIds":["rent_1"],"message":"Attachment queued"}`,
			text:     []string{"Attach request accepted", "vol_1", "bare-metal machine", "rent_1", "Attachment queued"},
		},
		{
			name: "delete", path: volumePath + "/terminate",
			args:     []string{"delete", "vol_1", "--yes"},
			body:     `{"storageVolumeId":"vol_1"}`,
			response: `{"storageVolumeId":"vol_1","message":"Termination queued"}`,
			text:     []string{"Deletion requested", "vol_1", "Termination queued"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			volumeConfig(t)
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				checkVolumeRequest(t, r, http.MethodPost, tc.path)
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read body: %v", err)
					return
				}
				checkJSON(t, string(body), tc.body)
				w.WriteHeader(http.StatusAccepted)
				_, _ = fmt.Fprint(w, tc.response)
			}))
			defer srv.Close()
			for _, output := range []string{"text", "json"} {
				args := append(append([]string{}, tc.args...), "--api-url", srv.URL)
				if output == "json" {
					args = append(args, "--json")
				}
				stdin := &confirmationReader{}
				got := runVolume(cmd.NewRootCmd(), stdin, args...)
				if stdin.reads != 0 || strings.Contains(got.stderr, "Continue?") {
					t.Errorf("unexpected confirmation prompt: %+v, reads=%d", got, stdin.reads)
				}
				if got.err != nil {
					t.Fatalf("%s: %+v", output, got)
				}
				if tc.name == "create" {
					checkText(t, got.stderr, "training-data", "us-central-1", "256 GB", "charges apply")
				} else if got.stderr != "" {
					t.Errorf("unexpected stderr: %q", got.stderr)
				}
				if output == "json" {
					checkJSON(t, got.stdout, tc.response)
				} else {
					checkText(t, got.stdout, tc.text...)
				}
			}
			if got := requests.Load(); got != 2 {
				t.Errorf("sent %d requests; want one per execution", got)
			}
		})
	}
}

func TestVolumeDeleteHandlesEmptyAcceptance(t *testing.T) {
	volumeConfig(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		checkVolumeRequest(t, r, http.MethodPost, volumePath+"/terminate")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	got := runVolume(cmd.NewRootCmd(), strings.NewReader(""), "delete", "vol_1", "--yes", "--api-url", srv.URL)
	if got.err != nil || got.stderr != "" || requests.Load() != 1 {
		t.Fatalf("got %+v after %d requests", got, requests.Load())
	}
	checkText(t, got.stdout, "Deletion requested", "vol_1", "hb volume ls")
	got = runVolume(cmd.NewRootCmd(), strings.NewReader(""), "delete", "vol_1", "--yes", "--api-url", srv.URL, "--json")
	if got.err != nil || got.stderr != "" || requests.Load() != 2 {
		t.Fatalf("got %+v after %d requests", got, requests.Load())
	}
	checkJSON(t, got.stdout, "null")
}

func TestVolumeCreateOutcomeUnknownDoesNotRetry(t *testing.T) {
	volumeConfig(t)
	labels := make(chan string, 10)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		checkVolumeRequest(t, r, http.MethodPost, volumePath)
		var body hyperbolic.CreateStorageVolumeParams
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode create body: %v", err)
		}
		// The server records the request before the response fails.
		select {
		case labels <- body.Label:
		default:
			t.Error("too many requests")
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	root := cmd.NewRootCmd()
	args := []string{"create", "--region", "us-central-1", "--size-gb", "256", "--api-url", srv.URL, "--json"}
	var previousLabel string
	for n := int32(1); n <= 2; n++ {
		got := runVolume(root, strings.NewReader(""), append(args, "--yes")...)
		if !hyperbolic.IsOutcomeUnknown(got.err) || got.stdout != "" || requests.Load() != n {
			t.Fatalf("got %+v after %d requests; want one attempted mutation and unknown outcome", got, requests.Load())
		}
		label := <-labels
		if !strings.HasPrefix(label, "hb-volume-") || label == previousLabel {
			t.Errorf("generated label %q is missing or reused", label)
		}
		previousLabel = label
		checkText(t, got.stderr, label)
		checkText(t, got.err.Error(), "may have taken effect", "hb volume ls --json", label, "us-central-1", "missing match is not proof")
	}
	got := runVolume(root, strings.NewReader("yes\n"), args...)
	if got.err == nil || !strings.Contains(got.err.Error(), "pass --yes") || requests.Load() != 2 {
		t.Fatalf("previous --yes carried over: %+v after %d requests", got, requests.Load())
	}
}

type confirmationReader struct{ reads int }

func (r *confirmationReader) Read(_ []byte) (int, error) {
	r.reads++
	return 0, io.EOF
}

func TestVolumePreparationRejectsUnsafeURLWithoutFetchingOrReading(t *testing.T) {
	volumeConfig(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	t.Setenv(config.EnvAPIURL, srv.URL)
	for _, args := range [][]string{
		{"options"}, {"ls"}, {"create", "--region", "us-central-1", "--size-gb", "256"},
		{"update", "vol_1", "--size-gb", "512"}, {"attach", "vol_1", "--machine", "rent_1"}, {"delete", "vol_1"},
	} {
		t.Run(args[0], func(t *testing.T) {
			stdin := &confirmationReader{}
			got := runVolume(cmd.NewRootCmd(), stdin, append(args, "--api-url", "http://remote.example.com", "--json")...)
			if got.err == nil || !strings.Contains(got.err.Error(), "refusing plaintext") {
				t.Fatalf("want unsafe URL error before prompting; got %+v", got)
			}
			if got.stdout != "" || stdin.reads != 0 || requests.Load() != 0 {
				t.Fatalf("unsafe URL produced stdout, read stdin or made a request: %+v, reads=%d requests=%d", got, stdin.reads, requests.Load())
			}
		})
	}
}

func TestVolumePreparationRejectsUnguardedAndInvalidWrites(t *testing.T) {
	volumeConfig(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"create requires yes in JSON", []string{"create", "--region", "us-central-1", "--size-gb", "256", "--json"}, "pass --yes"},
		{"resize requires yes without a terminal", []string{"update", "vol_1", "--size-gb", "512"}, "pass --yes"},
		{"resize requires yes in JSON", []string{"update", "vol_1", "--size-gb", "512", "--json"}, "pass --yes"},
		{"delete requires yes without a terminal", []string{"delete", "vol_1"}, "pass --yes"},
		{"delete requires yes in JSON", []string{"delete", "vol_1", "--json"}, "pass --yes"},
		{"create requires region", []string{"create", "--size-gb", "256", "--yes"}, "--region is required"},
		{"create rejects invalid size step", []string{"create", "--region", "us-central-1", "--size-gb", "257", "--yes"}, "multiple of 256"},
		{"create rejects invalid label", []string{"create", "--region", "us-central-1", "--size-gb", "256", "--label", "bad/label", "--yes"}, "--label must"},
		{"no changes", []string{"update", "vol_1", "--yes"}, "specify --size-gb, --label, or both"},
		{"resize rejects invalid size", []string{"update", "vol_1", "--size-gb", "64001", "--yes"}, "between 256 and 64000"},
		{"update rejects empty label", []string{"update", "vol_1", "--label", ""}, "--label must"},
		{"attach requires machine ID", []string{"attach", "vol_1", "--machine", " "}, "--machine requires a bare-metal machine ID"},
		{"attach rejects old flag", []string{"attach", "vol_1", "--rental", "rent_1"}, "unknown flag: --rental"},
		{"delete requires volume ID", []string{"delete", " ", "--yes"}, "VOLUME_ID must not be empty"},
		{"invalid output", []string{"ls", "--output", "ndjson"}, "unknown output format"},
		{"delete rejects conflicting output flags", []string{"delete", "vol_1", "--yes", "--output", "text", "--json"}, "--json and --output select different output formats"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdin := &confirmationReader{}
			got := runVolume(cmd.NewRootCmd(), stdin, append(tc.args, "--api-url", srv.URL)...)
			if got.err == nil || !strings.Contains(got.err.Error(), tc.want) {
				t.Fatalf("error = %v; want %q", got.err, tc.want)
			}
			if got.stdout != "" || stdin.reads != 0 || requests.Load() != 0 {
				t.Fatalf("preparation failure produced stdout, read stdin or made a request: %+v, reads=%d requests=%d", got, stdin.reads, requests.Load())
			}
		})
	}
}

func TestVolumeYesDoesNotCarryOverAfterInvalidInvocation(t *testing.T) {
	volumeConfig(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	for _, invocation := range []struct {
		args      []string
		argsError string
	}{
		{[]string{"create", "--region", "us-central-1", "--size-gb", "256"}, `unknown command "extra"`},
		{[]string{"update", "vol_1", "--size-gb", "512"}, "accepts 1 arg(s), received 2"},
		{[]string{"delete", "vol_1"}, "accepts 1 arg(s), received 2"},
	} {
		for _, tc := range []struct{ name, extra, want string }{
			{"flag parse error", "--unknown-flag", "unknown flag"},
			{"invalid args", "extra", invocation.argsError},
		} {
			t.Run(invocation.args[0]+"/"+tc.name, func(t *testing.T) {
				root := cmd.NewRootCmd()
				stdin := &confirmationReader{}
				validArgs := append(append([]string{}, invocation.args...), "--api-url", srv.URL, "--json")
				got := runVolume(root, stdin, append(validArgs, "--yes", tc.extra)...)
				if got.err == nil || !strings.Contains(got.err.Error(), tc.want) || got.stdout != "" {
					t.Fatalf("invalid invocation: %+v, want error containing %q and empty stdout", got, tc.want)
				}
				got = runVolume(root, stdin, validArgs...)
				if got.err == nil || !strings.Contains(got.err.Error(), "pass --yes") || got.stdout != "" {
					t.Fatalf("retry without --yes: %+v, want confirmation error and empty stdout", got)
				}
				if stdin.reads != 0 {
					t.Errorf("command read stdin %d times", stdin.reads)
				}
			})
		}
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("requests = %d, want none", got)
	}
}

func TestVolumeAPIUnauthorized(t *testing.T) {
	volumeConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkVolumeRequest(t, r, http.MethodGet, volumePath)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	got := runVolume(cmd.NewRootCmd(), strings.NewReader(""), "ls", "--api-url", srv.URL)
	if !hyperbolic.IsUnauthorized(got.err) || got.stdout != "" {
		t.Fatalf("expected unauthorized API error, got %+v", got)
	}
	checkText(t, got.err.Error(), "API rejected the credential", "hb account key")
}
