package browser

import (
	"slices"
	"testing"

	"github.com/chromedp/cdproto/network"
)

func TestUpdateTraceDistinguishesRequestOutcomes(t *testing.T) {
	var trace updateTrace
	trace.reset("https://moneyforward.com/accounts")

	// Ignore third-party origins and non-document/XHR/fetch resources.
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "third-party",
		Type:      network.ResourceTypeFetch,
		Request:   &network.Request{URL: "https://analytics.example.com/collect"},
	})
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "image",
		Type:      network.ResourceTypeImage,
		Request:   &network.Request{URL: "https://moneyforward.com/logo.png"},
	})

	// Same-origin fetch that receives HTTP 200 after a 302 redirect.
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "req-ok",
		Type:      network.ResourceTypeFetch,
		Request:   &network.Request{URL: "https://moneyforward.com/accounts/all_update"},
	})
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID:        "req-ok",
		Type:             network.ResourceTypeFetch,
		Request:          &network.Request{URL: "https://moneyforward.com/accounts"},
		RedirectResponse: &network.Response{Status: 302},
	})
	trace.recordResponse(&network.EventResponseReceived{
		RequestID: "req-ok",
		Type:      network.ResourceTypeFetch,
		Response:  &network.Response{URL: "https://moneyforward.com/accounts", Status: 200},
	})

	// Subdomain XHR that remains in flight.
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "req-pending",
		Type:      network.ResourceTypeXHR,
		Request:   &network.Request{URL: "https://api.moneyforward.com/v1/reload"},
	})

	// Document request that fails at the network layer.
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "req-fail",
		Type:      network.ResourceTypeDocument,
		Request:   &network.Request{URL: "https://moneyforward.com/accounts"},
	})
	trace.recordLoadingFailed(&network.EventLoadingFailed{
		RequestID: "req-fail",
		Canceled:  false,
	})

	// Request whose LoadingFailed event arrives before RequestWillBeSent.
	trace.recordLoadingFailed(&network.EventLoadingFailed{
		RequestID: "req-canceled",
		Canceled:  true,
	})
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "req-canceled",
		Type:      network.ResourceTypeXHR,
		Request:   &network.Request{URL: "https://moneyforward.com/accounts/reload"},
	})

	trace.recordDialog(true)

	got := trace.summary()
	if got.Dialog != "accepted" {
		t.Fatalf("dialog=%q want accepted", got.Dialog)
	}
	if got.RequestsSent != 4 || got.ResponsesReceived != 1 || got.PendingRequests != 1 || got.FailedRequests != 1 || got.CanceledRequests != 1 {
		t.Fatalf("unexpected counts: %+v", got)
	}
	if !slices.Equal(got.ResponseStatuses, []int{200, 302}) {
		t.Fatalf("responseStatuses=%v want [200 302]", got.ResponseStatuses)
	}

	// Events after stop() must not mutate the summary.
	trace.stop()
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "req-after-stop",
		Type:      network.ResourceTypeFetch,
		Request:   &network.Request{URL: "https://moneyforward.com/accounts"},
	})
	if after := trace.summary(); after.RequestsSent != 4 {
		t.Fatalf("events recorded after stop: %+v", after)
	}
}

func TestUpdateTraceOutOfOrderResponse(t *testing.T) {
	var trace updateTrace
	trace.reset("http://127.0.0.1:8080/accounts")

	// ResponseReceived arrives before RequestWillBeSent.
	trace.recordResponse(&network.EventResponseReceived{
		RequestID: "r1",
		Type:      network.ResourceTypeFetch,
		Response:  &network.Response{URL: "http://127.0.0.1:8080/update", Status: 503},
	})
	trace.recordRequest(&network.EventRequestWillBeSent{
		RequestID: "r1",
		Type:      network.ResourceTypeFetch,
		Request:   &network.Request{URL: "http://127.0.0.1:8080/update"},
	})

	got := trace.summary()
	if got.RequestsSent != 1 || got.ResponsesReceived != 1 || got.PendingRequests != 0 {
		t.Fatalf("unexpected counts: %+v", got)
	}
	if !slices.Equal(got.ResponseStatuses, []int{503}) {
		t.Fatalf("responseStatuses=%v want [503]", got.ResponseStatuses)
	}
}

func TestUpdateTraceNoRequests(t *testing.T) {
	var trace updateTrace
	trace.reset("https://moneyforward.com/accounts")
	got := trace.summary()
	if got.Dialog != "none" || got.RequestsSent != 0 || got.ResponsesReceived != 0 || got.PendingRequests != 0 || len(got.ResponseStatuses) != 0 {
		t.Fatalf("unexpected empty summary: %+v", got)
	}
}
