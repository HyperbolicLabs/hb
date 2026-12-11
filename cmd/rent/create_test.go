package rent

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/HyperbolicLabs/hyperbolic-go/hyperbolictest"
)

func TestCreateOutcomeUnknownReconcilesByLabelWithoutRetry(t *testing.T) {
	srv := hyperbolictest.NewServer(t)
	rentalEnv(t, srv.APIKey)
	srv.InjectFault(hyperbolictest.Fault{Method: http.MethodPost, Path: hyperbolictest.PathRentals, Status: http.StatusServiceUnavailable, AfterCommit: true})
	got := run(t, t.Context(), NewRentCmd(), srv.URL, "create", "--gpu", "h100", "--count", "1", "--region", "us-central-1", "--yes", "--output", "json")
	if !hyperbolic.IsOutcomeUnknown(got.err) || got.stdout != "" {
		t.Fatalf("create = %+v", got)
	}
	active := srv.ActiveRentals()
	if len(active) != 1 || srv.Requests(http.MethodPost, hyperbolictest.PathRentals) != 1 {
		t.Fatalf("active rentals = %d, create requests = %d", len(active), srv.Requests(http.MethodPost, hyperbolictest.PathRentals))
	}
	label := active[0].Label.GetOrEmpty()
	if !strings.HasPrefix(label, "hb-rent-") || !strings.Contains(got.stderr, `label "`+label+`"`) ||
		!strings.Contains(got.stderr, "Estimated GPU price") || !strings.Contains(got.stderr, "not guaranteed") {
		t.Fatalf("expected generated label and price warning in stderr, label=%q result=%+v", label, got)
	}
	for _, command := range []string{"list", "history"} {
		if !strings.Contains(got.err.Error(), "hb rent "+command+" --label '"+label+"' --all") {
			t.Errorf("missing %s reconciliation: %v", command, got.err)
		}
	}
	matches := mustJSON[[]hyperbolic.RentalWithStatus](t, run(t, t.Context(), NewListCmd(), srv.URL, "--label", label, "--all", "--output", "json"))
	if len(matches) != 1 || matches[0].RentalID != active[0].RentalID {
		t.Fatalf("could not reconcile by the generated label: %+v", matches)
	}
}

func TestCreateBareMetalSendsOnlyOnDemandSelection(t *testing.T) {
	var posts atomic.Int32
	srv := rentalServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/on-demand/rental-options":
			respond(w, `[
				{"gpuType":"h100","gpuCount":8,"region":"us-central-1","machineType":"bare-metal","connectionType":"infiniband","enabled":true,"costPerHourCents":1550,"totalAvailable":8},
				{"gpuType":"h100","gpuCount":8,"region":"us-central-1","machineType":"bare-metal","connectionType":"ethernet","enabled":true,"costPerHourCents":1600}]`)
		case r.Method == http.MethodPost && r.URL.Path == hyperbolictest.PathRentals:
			posts.Add(1)
			p := readBody[hyperbolic.CreateRentalParams](t, r)
			if p.RentalType != hyperbolic.RentalTypeBareMetal || p.GPUCount != 8 || p.GPUType == nil || *p.GPUType != "h100" ||
				p.Region == nil || *p.Region != "us-central-1" || p.TermType == nil || *p.TermType != hyperbolic.TermTypeOnDemand ||
				p.NetworkType == nil || *p.NetworkType != hyperbolic.CreateRentalParamsNetworkTypeInfiniband ||
				p.SSHPublicKeyID == nil || *p.SSHPublicKeyID != 42 || p.Label == nil || *p.Label != "training job" || p.TermPeriodDays != nil || p.CustomPorts != nil {
				t.Errorf("create request = %+v", p)
			}
			respond(w, `{"rentalId":"rnt_bare"}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	got := run(t, t.Context(), NewCreateCmd(), srv.URL, "--gpu", "h100", "--count", "8", "--region", "us-central-1", "--type", "bare-metal", "--network", "infiniband", "--ssh-key", "42", "--label", "training job", "--yes", "--output", "json")
	r := mustJSON[struct{ RentalID string }](t, got)
	if r.RentalID != "rnt_bare" || posts.Load() != 1 || !strings.Contains(got.stderr, "$15.50 USD/hour") {
		t.Fatalf("bare metal create = %+v, posts=%d", got, posts.Load())
	}
}

func TestCreatePreflightBlocksInvalidOrUnconfirmedSelections(t *testing.T) {
	srv := rentalServer(t, func(_ http.ResponseWriter, _ *http.Request) { t.Error("invalid input made an API request") })
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--region", "us-central-1", "--count", "1", "--yes"}, "--gpu"},
		{[]string{"--gpu", "h100", "--region", "us-central-1", "--count", "1", "--type", "bare-metal", "--yes"}, "requires --network"},
		{[]string{"--gpu", "h100", "--region", "us-central-1", "--count", "1", "--type", "bare-metal", "--network", "ethernet", "--yes"}, "multiples of eight"},
		{[]string{"--gpu", "h100", "--region", "us-central-1", "--count", "1", "--network", "ethernet", "--yes"}, "only for bare-metal"},
		{[]string{"--gpu", "h100", "--region", "us-central-1", "--count", "1", "--output", "json"}, "confirmation required"},
	} {
		expectError(t, run(t, t.Context(), NewCreateCmd(), srv.URL, tc.args...), tc.want)
	}
}

func TestCreateDoesNotUsePartialModelOrSpotOnlyCapacity(t *testing.T) {
	srv := rentalServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("a create was submitted for an ineligible option")
		}
		respond(w, `[
			{"gpuType":"h100","gpuCount":1,"region":"us-central-1","machineType":"virtual-machine","enabled":true,"costPerHourCents":275,"spotOnly":true},
			{"gpuType":"h100","gpuCount":1,"region":"us-central-1","machineType":"virtual-machine","enabled":true,"costPerHourCents":275,"totalAvailable":0}]`)
	})
	for _, gpu := range []string{"h10", "h100"} {
		expectError(t, run(t, t.Context(), NewCreateCmd(), srv.URL, "--gpu", gpu, "--region", "us-central-1", "--count", "1", "--yes"), "no available on-demand option")
	}
}

func TestCreateDoesNotFollowMutationRedirect(t *testing.T) {
	var posts atomic.Int32
	srv := rentalServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			respond(w, `[{"gpuType":"h100","gpuCount":1,"region":"us-central-1","machineType":"virtual-machine","enabled":true,"costPerHourCents":275}]`)
			return
		}
		if posts.Add(1) != 1 || r.URL.Path != hyperbolictest.PathRentals {
			t.Errorf("creation replayed at %s", r.URL.Path)
			return
		}
		http.Redirect(w, r, "/replayed", http.StatusTemporaryRedirect)
	})
	result := run(t, t.Context(), NewCreateCmd(), srv.URL, "--gpu", "h100", "--region", "us-central-1", "--count", "1", "--yes")
	expectError(t, result, "create rental may have taken effect")
	if !hyperbolic.IsOutcomeUnknown(result.err) {
		t.Errorf("redirect error = %v, want unknown outcome", result.err)
	}
	if posts.Load() != 1 {
		t.Fatalf("sent %d mutations", posts.Load())
	}
}
