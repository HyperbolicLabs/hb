package rent

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
)

func TestReservationConvertUsesAcceptedIntegerQuote(t *testing.T) {
	for _, tc := range []struct {
		name, price, expected, wantErr string
		quoteOnly                      bool
	}{
		{name: "accepted", price: "1250", expected: "1250"},
		{name: "changed", price: "1300", expected: "1250", wantErr: "quote changed"},
		{name: "fractional", price: "1250.5", expected: "1250", wantErr: "cannot be submitted as an exact positive integer"},
		{name: "zero", price: "0", expected: "1", wantErr: "cannot be submitted as an exact positive integer"},
		{name: "out of range", price: "9007199254740992", expected: "1", wantErr: "cannot be submitted as an exact positive integer"},
		{name: "fractional read only", price: "1250.5", quoteOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts atomic.Int32
			srv := rentalServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/v2/on-demand/get-reserved-conversion-quote":
					if r.URL.Query().Get("rentalId") != "r1" || r.URL.Query().Get("termPeriodDays") != "7" {
						t.Errorf("quote query = %s", r.URL.RawQuery)
					}
					respond(w, fmt.Sprintf(`{"requestedOption":{"termPeriodDays":7,"totalPriceCents":%s}}`, tc.price))
				case r.Method == http.MethodPost && r.URL.Path == "/v2/on-demand/convert-to-reserved":
					posts.Add(1)
					p := readBody[hyperbolic.ConvertRentalToReservedParams](t, r)
					if p != (hyperbolic.ConvertRentalToReservedParams{RentalID: "r1", TermPeriodDays: 7, ExpectedTotalPriceCents: 1250}) {
						t.Errorf("convert body = %+v", p)
					}
					respond(w, `{"rentalId":"r1","reservedUntil":"2027-01-08T00:00:00Z","amountChargedCents":1250}`)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			args := []string{"r1", "--days", "7", "--output", "json"}
			if tc.quoteOnly {
				got := mustJSON[hyperbolic.ReservedConversionQuote](t, run(t, t.Context(), NewReservationConvertCmd(), srv.URL, append(args, "--quote")...))
				if got.RequestedOption == nil || got.RequestedOption.TotalPriceCents != 1250.5 || posts.Load() != 0 {
					t.Fatalf("quote = %+v, posts = %d", got, posts.Load())
				}
				return
			}
			got := run(t, t.Context(), NewReservationConvertCmd(), srv.URL, append(args, "--yes", "--expected-total-price-cents", tc.expected)...)
			if tc.wantErr != "" {
				expectError(t, got, tc.wantErr)
				if posts.Load() != 0 {
					t.Fatal("converted despite failing quote guard")
				}
				return
			}
			if r := mustJSON[hyperbolic.ReservedRentalConversion](t, got); r.RentalID != "r1" || posts.Load() != 1 {
				t.Fatalf("conversion = %+v, posts = %d", r, posts.Load())
			}
		})
	}
}

func TestReservationExtendRequiresTheQuotedCurrentEnd(t *testing.T) {
	const current, proposed = "2027-01-01T00:00:00.123Z", "2027-01-08T00:00:00.123Z"
	var reads, posts atomic.Int32
	srv := rentalServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/on-demand/get-reservation-extension-quote":
			reads.Add(1)
			respond(w, fmt.Sprintf(`{"reservedUntil":%q,"requestedOption":{"termPeriodDays":7,"totalPriceCents":1250,"newReservedUntil":%q}}`, current, proposed))
		case r.Method == http.MethodPost && r.URL.Path == "/v2/on-demand/extend-reserved":
			posts.Add(1)
			p := readBody[hyperbolic.ExtendReservedRentalParams](t, r)
			if p.RentalID != "r1" || p.TermPeriodDays != 7 || p.ExpectedTotalPriceCents != 1250 || utcTimestamp(p.CurrentReservedUntil) != current {
				t.Errorf("extend body = %+v", p)
			}
			respond(w, fmt.Sprintf(`{"rentalId":"r1","reservedUntil":%q,"amountChargedCents":1250}`, proposed))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	args := []string{"r1", "--days", "7", "--output", "json", "--yes", "--expected-total-price-cents", "1250"}
	expectError(t, run(t, t.Context(), NewReservationExtendCmd(), srv.URL, args...), "--current-reserved-until")
	if reads.Load() != 0 {
		t.Fatal("missing script guard should be rejected before fetching")
	}
	expectError(t, run(t, t.Context(), NewReservationExtendCmd(), srv.URL, append(args, "--current-reserved-until", proposed)...), "reservation end changed")
	if posts.Load() != 0 {
		t.Fatal("extended with the proposed end instead of the current end")
	}
	got := mustJSON[hyperbolic.ReservedRentalExtension](t, run(t, t.Context(), NewReservationExtendCmd(), srv.URL, append(args, "--current-reserved-until", current)...))
	if utcTimestamp(got.ReservedUntil) != proposed || posts.Load() != 1 || reads.Load() != 2 {
		t.Fatalf("extension = %+v, reads = %d, posts = %d", got, reads.Load(), posts.Load())
	}
}
