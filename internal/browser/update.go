package browser

import (
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/chromedp/cdproto/network"
)

// UpdateSummary holds privacy-safe, aggregate network and dialog observations
// from a single update window (BeginUpdate to EndUpdate). It never stores URLs,
// headers, request/response bodies, or account identifiers.
type UpdateSummary struct {
	Dialog            string `json:"dialog"`
	RequestsSent      int    `json:"requestsSent"`
	ResponsesReceived int    `json:"responsesReceived"`
	PendingRequests   int    `json:"pendingRequests"`
	FailedRequests    int    `json:"failedRequests"`
	CanceledRequests  int    `json:"canceledRequests"`
	ResponseStatuses  []int  `json:"responseStatuses,omitempty"`
}

type updateReqState struct {
	seenRequest  bool
	seenResponse bool
	failed       bool
	canceled     bool
	statuses     []int
}

type updateTrace struct {
	mu                  sync.Mutex
	active              bool
	expectedScheme      string
	expectedHost        string
	expectedHostname    string
	expectedPort        string
	dialog              string
	requests            map[network.RequestID]*updateReqState
	failedBeforeRequest map[network.RequestID]bool
}

func (b *Browser) BeginUpdate(bulk bool, targetURL string) {
	b.unexpected.Store(false)
	b.update.reset(targetURL)
	if bulk {
		b.pending.Store(1)
	} else {
		b.pending.Store(2)
	}
}

func (b *Browser) EndUpdate() {
	b.pending.Store(0)
	b.update.stop()
}

func (b *Browser) UpdateSummary() UpdateSummary {
	return b.update.summary()
}

func (t *updateTrace) reset(targetURL string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.active = true
	t.dialog = "none"
	t.requests = map[network.RequestID]*updateReqState{}
	t.failedBeforeRequest = map[network.RequestID]bool{}
	t.expectedScheme = ""
	t.expectedHost = ""
	t.expectedHostname = ""
	t.expectedPort = ""
	if u, err := url.Parse(targetURL); err == nil && u.Scheme != "" && u.Host != "" {
		t.expectedScheme = strings.ToLower(u.Scheme)
		t.expectedHost = strings.ToLower(u.Host)
		t.expectedHostname = strings.ToLower(u.Hostname())
		t.expectedPort = u.Port()
	}
}

func (t *updateTrace) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.active = false
}

func (t *updateTrace) matchesTarget(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if t.expectedHost == "" {
		return true
	}
	if scheme != t.expectedScheme {
		return false
	}
	if strings.ToLower(u.Host) == t.expectedHost {
		return true
	}
	return u.Port() == t.expectedPort && strings.HasSuffix(strings.ToLower(u.Hostname()), "."+t.expectedHostname)
}

func trackedResourceType(rt network.ResourceType) bool {
	switch rt {
	case network.ResourceTypeDocument, network.ResourceTypeXHR, network.ResourceTypeFetch:
		return true
	default:
		return false
	}
}

func (t *updateTrace) ensureRequestLocked(id network.RequestID) *updateReqState {
	st, ok := t.requests[id]
	if !ok {
		st = &updateReqState{}
		t.requests[id] = st
	}
	if canceled, hadFailure := t.failedBeforeRequest[id]; hadFailure {
		delete(t.failedBeforeRequest, id)
		if canceled {
			st.canceled = true
		} else {
			st.failed = true
		}
	}
	return st
}

func (t *updateTrace) recordRequest(ev *network.EventRequestWillBeSent) {
	if ev == nil || ev.Request == nil || !trackedResourceType(ev.Type) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active || !t.matchesTarget(ev.Request.URL) {
		return
	}
	st := t.ensureRequestLocked(ev.RequestID)
	st.seenRequest = true
	if ev.RedirectResponse != nil && ev.RedirectResponse.Status > 0 {
		st.statuses = append(st.statuses, int(ev.RedirectResponse.Status))
	}
}

func (t *updateTrace) recordResponse(ev *network.EventResponseReceived) {
	if ev == nil || ev.Response == nil || !trackedResourceType(ev.Type) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active || !t.matchesTarget(ev.Response.URL) {
		return
	}
	st := t.ensureRequestLocked(ev.RequestID)
	st.seenResponse = true
	if ev.Response.Status > 0 {
		st.statuses = append(st.statuses, int(ev.Response.Status))
	}
}

func (t *updateTrace) recordLoadingFailed(ev *network.EventLoadingFailed) {
	if ev == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active {
		return
	}
	st, ok := t.requests[ev.RequestID]
	if !ok {
		t.failedBeforeRequest[ev.RequestID] = ev.Canceled
		return
	}
	if ev.Canceled {
		st.canceled = true
	} else {
		st.failed = true
	}
}

func (t *updateTrace) recordDialog(accepted bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active {
		return
	}
	if !accepted {
		t.dialog = "unexpected"
	} else if t.dialog == "none" {
		t.dialog = "accepted"
	}
}

func (t *updateTrace) summary() UpdateSummary {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := UpdateSummary{Dialog: t.dialog}
	if out.Dialog == "" {
		out.Dialog = "none"
	}
	statusSet := map[int]bool{}
	for _, st := range t.requests {
		out.RequestsSent++
		switch {
		case st.seenResponse:
			out.ResponsesReceived++
		case st.failed:
			out.FailedRequests++
		case st.canceled:
			out.CanceledRequests++
		default:
			out.PendingRequests++
		}
		for _, code := range st.statuses {
			statusSet[code] = true
		}
	}
	if len(statusSet) > 0 {
		out.ResponseStatuses = make([]int, 0, len(statusSet))
		for code := range statusSet {
			out.ResponseStatuses = append(out.ResponseStatuses, code)
		}
		slices.Sort(out.ResponseStatuses)
	}
	return out
}
