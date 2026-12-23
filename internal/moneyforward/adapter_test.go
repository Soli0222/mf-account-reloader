package moneyforward

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/Soli0222/mf-account-reloader/internal/browser"
	"github.com/Soli0222/mf-account-reloader/internal/failure"
	"github.com/chromedp/cdproto"
)

func TestClassifyClick(t *testing.T) {
	cases := []struct {
		name       string
		clicked    bool
		clickedErr string
		err        error
		want       string
	}{
		{"clicked", true, "", nil, "clicked"},
		{"not clicked", false, "", nil, "not_clicked"},
		{"control changed", false, "control", nil, "control_changed"},
		{"navigation interrupted", false, "", &cdproto.Error{Code: -32000, Message: "Execution context was destroyed."}, "navigation_interrupted"},
		{"timeout", false, "", context.DeadlineExceeded, "timeout"},
		{"script error", false, "", failure.New(4, "page structure could not be interpreted"), "script_error"},
		{"call error", false, "", errors.New("cdp transport error"), "call_error"},
	}
	for _, tc := range cases {
		if got := classifyClick(tc.clicked, tc.clickedErr, tc.err); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestLogUpdateFailureEmitsSafeDiagnostics(t *testing.T) {
	var buf bytes.Buffer
	adapter := &Adapter{
		AccountsURL: "https://moneyforward.com/accounts",
		Logger:      slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})),
	}
	diag := updateDiagnostics{
		click:              "clicked",
		probeAttempts:      42,
		lastProbeState:     "ok",
		lastDocumentStatus: 200,
		sawOK:              true,
		updatingBefore:     0,
		updatingAfter:      0,
		receiptPresent:     false,
		receiptChanged:     false,
		bulkEnabledAfter:   false,
	}
	summary := browser.UpdateSummary{
		Dialog:            "none",
		RequestsSent:      1,
		ResponsesReceived: 1,
		ResponseStatuses:  []int{503},
	}
	adapter.logUpdateFailure(true, diag, summary, failure.New(4, "update receipt could not be confirmed; request was not resent"))

	raw := buf.String()
	var entry map[string]any
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		t.Fatalf("invalid json log: %v\n%s", err, raw)
	}
	if entry["msg"] != "update confirmation failed" || entry["target"] != "bulk" || entry["click"] != "clicked" {
		t.Fatalf("unexpected header fields: %v", entry)
	}
	if entry["requestsSent"] != float64(1) || entry["responsesReceived"] != float64(1) || entry["lastProbeState"] != "ok" {
		t.Fatalf("unexpected diagnostic fields: %v", entry)
	}
	if entry["bulkEnabledAfter"] != false || entry["receiptPresent"] != false || entry["lastDocumentStatus"] != float64(200) {
		t.Fatalf("unexpected dom/status fields: %v", entry)
	}
	if strings.Contains(raw, "moneyforward.com") {
		t.Fatalf("log leaked URL: %s", raw)
	}
}

func TestRecordProbeErrorPreservesStateOnDeadline(t *testing.T) {
	// When no prior probe succeeded, a deadline error is still recorded.
	first := updateDiagnostics{lastProbeState: "none"}
	first.recordProbeError(context.DeadlineExceeded, true)
	if first.lastProbeState != "probe_error" || first.lastProbeError != "operation deadline exceeded" {
		t.Fatalf("initial deadline not recorded: %+v", first)
	}

	// When a prior probe already succeeded, a final poll interrupted by the
	// polling loop's own deadline must not clobber the observed state.
	afterOK := updateDiagnostics{lastProbeState: "ok", sawOK: true}
	afterOK.recordProbeError(context.DeadlineExceeded, true)
	if afterOK.lastProbeState != "ok" || afterOK.lastProbeError != "" {
		t.Fatalf("deadline clobbered prior ok state: %+v", afterOK)
	}

	// Non-deadline errors are always recorded even if the deadline also expired.
	afterOK.recordProbeError(failure.New(1, "site request failed (HTTP 503)"), true)
	if afterOK.lastProbeState != "probe_error" || afterOK.lastProbeError != "site request failed (HTTP 503)" {
		t.Fatalf("non-deadline error was not recorded: %+v", afterOK)
	}
}
