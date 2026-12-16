package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

// Dispatcher sends non-blocking Discord webhook embeds with short timeouts.
type Dispatcher struct {
	client *http.Client
	wg     sync.WaitGroup
}

func isDisallowedWebhookIP(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

// NewDispatcher creates an async webhook dispatcher with SSRF and redirect protections.
func NewDispatcher() *Dispatcher {
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("webhook host resolved no IP addresses")
			}
			for _, ip := range ips {
				if isDisallowedWebhookIP(ip) {
					return nil, errors.New("blocked webhook target IP")
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
	}
	return &Dispatcher{
		client: &http.Client{
			Timeout:   5 * time.Second,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Wait blocks until in-flight webhooks complete during shutdown.
func (d *Dispatcher) Wait() {
	d.wg.Wait()
}

// NotifyTransaction posts new transaction embeds to subscribed webhooks.
func (d *Dispatcher) NotifyTransaction(fcName string, endpoints []domain.WebhookEndpoint, tx domain.Transaction) {
	color := 0x3498DB
	switch tx.Kind {
	case "deposit", "income":
		color = 0x2ECC71
	case "expense":
		color = 0xE74C3C
	case "withdrawal":
		color = 0xE67E22
	case "loan":
		color = 0xF39C12
	}
	fields := []map[string]any{
		{"name": "Date", "value": tx.TxDate, "inline": true},
		{"name": "Type", "value": tx.Kind, "inline": true},
		{"name": "Amount", "value": formatGil(tx.AmountGil) + " Gil", "inline": true},
		{"name": "Category", "value": emptyDash(tx.Category), "inline": true},
		{"name": "Member", "value": emptyDash(tx.MemberName), "inline": true},
		{"name": "Source", "value": emptyDash(tx.Source), "inline": true},
	}
	if tx.Details != "" {
		fields = append(fields, map[string]any{"name": "Details", "value": tx.Details, "inline": false})
	}
	payload := buildEmbedPayload(
		fmt.Sprintf("%s — New Transaction (%s)", emptyDefault(fcName, "Free Company"), tx.Kind),
		fmt.Sprintf("Scope: **%s** · Chest Flow: **%+d Gil**", tx.Scope, tx.ChestFlowGil),
		color,
		fields,
	)
	for _, ep := range endpoints {
		if ep.NotifyOnTx {
			d.postAsync(ep.ID, ep.URL, payload)
		}
	}
}

// NotifyAudit posts chest audit embeds to subscribed webhooks.
func (d *Dispatcher) NotifyAudit(fcName string, endpoints []domain.WebhookEndpoint, audit domain.ChestAudit) {
	color := 0x2ECC71
	if audit.VarianceGil != 0 {
		color = 0xF39C12
	}
	fields := []map[string]any{
		{"name": "Actual Chest", "value": formatGil(audit.ActualGil) + " Gil", "inline": true},
		{"name": "Expected Ledger", "value": formatGil(audit.ExpectedGil) + " Gil", "inline": true},
		{"name": "Variance", "value": fmt.Sprintf("%+d Gil", audit.VarianceGil), "inline": true},
		{"name": "Status", "value": audit.Status, "inline": true},
		{"name": "Audited By", "value": audit.AuditedBy, "inline": true},
		{"name": "Date", "value": audit.AuditDate, "inline": true},
	}
	if audit.Notes != "" {
		fields = append(fields, map[string]any{"name": "Notes", "value": audit.Notes, "inline": false})
	}
	payload := buildEmbedPayload(
		fmt.Sprintf("%s — Chest Audit (%s)", emptyDefault(fcName, "Free Company"), audit.Status),
		"Company Chest Gil verification recorded.",
		color,
		fields,
	)
	for _, ep := range endpoints {
		if ep.NotifyOnAudit {
			d.postAsync(ep.ID, ep.URL, payload)
		}
	}
}

// NotifyDelta posts observed chest Gil change embeds when threshold is met.
func (d *Dispatcher) NotifyDelta(fcName string, endpoints []domain.WebhookEndpoint, delta domain.GilDelta) {
	absDelta := int64(math.Abs(float64(delta.DeltaGil)))
	color := 0x2ECC71
	if delta.DeltaGil < 0 {
		color = 0xE74C3C
	}
	fields := []map[string]any{
		{"name": "Delta", "value": fmt.Sprintf("%+d Gil", delta.DeltaGil), "inline": true},
		{"name": "New Balance", "value": formatGil(delta.NewGil) + " Gil", "inline": true},
		{"name": "Observed By", "value": emptyDefault(delta.ObservedBy, "Plugin"), "inline": true},
	}
	payload := buildEmbedPayload(
		fmt.Sprintf("%s — Company Chest Changed", emptyDefault(fcName, "Free Company")),
		"Observed in-game Company Chest Gil change.",
		color,
		fields,
	)
	for _, ep := range endpoints {
		if ep.NotifyOnDelta && absDelta >= ep.MinDeltaGil {
			d.postAsync(ep.ID, ep.URL, payload)
		}
	}
}

// NotifySubmarineReturn posts when a tracked submersible timer reaches return time.
func (d *Dispatcher) NotifySubmarineReturn(fcName string, endpoints []domain.WebhookEndpoint, sub domain.SubmarineSlot) {
	fields := []map[string]any{
		{"name": "Slot", "value": fmt.Sprintf("Sub %d", sub.SlotIndex), "inline": true},
		{"name": "Submarine", "value": emptyDefault(sub.Name, fmt.Sprintf("Sub %d", sub.SlotIndex)), "inline": true},
		{"name": "Route", "value": emptyDash(sub.RouteCode), "inline": true},
	}
	payload := buildEmbedPayload(
		fmt.Sprintf("%s — Submersible Returned", emptyDefault(fcName, "Free Company")),
		fmt.Sprintf("**%s** has returned from voyage.", emptyDefault(sub.Name, fmt.Sprintf("Sub %d", sub.SlotIndex))),
		0x1ABC9C,
		fields,
	)
	for _, ep := range endpoints {
		if ep.NotifyOnSubReturn {
			d.postAsync(ep.ID, ep.URL, payload)
		}
	}
}

// NotifyLowStock posts when workshop MRM stock drops below threshold.
func (d *Dispatcher) NotifyLowStock(fcName string, endpoints []domain.WebhookEndpoint, stock domain.StockSnapshot, threshold int) {
	fields := []map[string]any{
		{"name": "Total MRM", "value": fmt.Sprintf("%d", stock.TotalMRM), "inline": true},
		{"name": "Repair Cycles Left", "value": fmt.Sprintf("%d", stock.FullRepairsLeft), "inline": true},
		{"name": "Ceruleum Tanks", "value": fmt.Sprintf("%d", stock.TotalCeruleum), "inline": true},
	}
	payload := buildEmbedPayload(
		fmt.Sprintf("%s — Low Workshop Stock", emptyDefault(fcName, "Free Company")),
		fmt.Sprintf("Magitek Repair Materials below threshold (**%d**).", threshold),
		0xF39C12,
		fields,
	)
	for _, ep := range endpoints {
		if ep.NotifyOnAudit || ep.NotifyOnSubReturn {
			d.postAsync(ep.ID, ep.URL, payload)
		}
	}
}

// NotifySubmission posts when a player submits a financial entry for officer review.
func (d *Dispatcher) NotifySubmission(fcName string, endpoints []domain.WebhookEndpoint, subm domain.PendingSubmission) {
	fields := []map[string]any{
		{"name": "Submitted By", "value": emptyDash(subm.SubmittedByName), "inline": true},
		{"name": "Type", "value": subm.Kind, "inline": true},
		{"name": "Amount", "value": formatGil(subm.AmountGil) + " Gil", "inline": true},
		{"name": "Category", "value": emptyDash(subm.Category), "inline": true},
		{"name": "Date", "value": subm.TxDate, "inline": true},
	}
	if subm.Details != "" {
		fields = append(fields, map[string]any{"name": "Details", "value": subm.Details, "inline": false})
	}
	payload := buildEmbedPayload(
		fmt.Sprintf("%s — Pending Member Submission", emptyDefault(fcName, "Free Company")),
		"Review and approve or reject in CompanyLedger Web UI or Discord.",
		0x3498DB,
		fields,
	)
	for _, ep := range endpoints {
		if ep.NotifyOnTx {
			d.postAsync(ep.ID, ep.URL, payload)
		}
	}
}

func (d *Dispatcher) postAsync(endpointID int64, url string, payload []byte) {
	if url == "" || len(payload) == 0 {
		return
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := d.client.Do(req)
		if err != nil {
			// Never log webhook URL because it contains the secret token.
			log.Printf("webhook id=%d delivery error: %v", endpointID, err)
			return
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			log.Printf("webhook id=%d returned HTTP %d", endpointID, resp.StatusCode)
		}
	}()
}

func buildEmbedPayload(title, desc string, color int, fields []map[string]any) []byte {
	body := map[string]any{
		"username": "CompanyLedger-Server",
		"embeds": []map[string]any{
			{
				"title":       title,
				"description": desc,
				"color":       color,
				"fields":      fields,
				"timestamp":   time.Now().Format(time.RFC3339),
				"footer":      map[string]string{"text": "CompanyLedger-Server"},
			},
		},
	}
	b, _ := json.Marshal(body)
	return b
}

func formatGil(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := fmt.Sprintf("%d", v)
	n := len(s)
	if n <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var out bytes.Buffer
	if neg {
		out.WriteByte('-')
	}
	rem := n % 3
	if rem > 0 {
		out.WriteString(s[:rem])
		if n > rem {
			out.WriteByte(',')
		}
	}
	for i := rem; i < n; i += 3 {
		if i > rem {
			out.WriteByte(',')
		}
		out.WriteString(s[i : i+3])
	}
	return out.String()
}

func emptyDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func emptyDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
