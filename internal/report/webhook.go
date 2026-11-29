package report

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/packratlabs/packrat-cli/internal/query"
)

var webhookFormats = map[string]string{"claude_code": "Claude Code task", "json": "JSON"}

// QueueWebhook writes the app's queue webhook, then its recent deliveries.
func QueueWebhook(w io.Writer, s query.WebhookState) error {
	var b strings.Builder
	b.WriteString("=== " + s.App + " queue webhook\n\n")
	if s.Webhook == nil {
		b.WriteString("No queue webhook is set. Set one with: packrat queue webhook set --format claude-code --url URL\n")
	} else {
		fmt.Fprintf(&b, "Format   %s\nURL      %s\nSecret   ends …%s\n", format(s.Webhook.Format), s.Webhook.URL, s.Webhook.SecretHint)
	}
	if len(s.Deliveries) > 0 {
		b.WriteString("\nRecent deliveries\n" + deliveryTable(s.Deliveries))
	}
	return put(w, b.String())
}

// Deliveries writes the webhook's deliveries, newest first.
func Deliveries(w io.Writer, d query.Deliveries) error {
	if len(d.Deliveries) == 0 {
		return put(w, "The queue webhook of "+d.App+" sent nothing in the last 30 days.\n")
	}
	return put(w, "=== "+d.App+" queue webhook deliveries\n\n"+deliveryTable(d.Deliveries))
}

func deliveryTable(list []query.Delivery) string {
	rows := [][]string{{"DELIVERY", "SENT", "ITEM", "RESPONSE", "TRIES"}}
	for _, d := range list {
		sent := ""
		if d.SentAt != nil {
			sent = stamp(*d.SentAt)
		}
		rows = append(rows, []string{d.ID, sent, item(d), response(d), fmt.Sprint(max(d.Attempts, 1))})
	}
	widths := make([]int, 4)
	for _, row := range rows {
		for i := range widths {
			widths[i] = max(widths[i], len(row[i]))
		}
	}
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "%-*s  %-*s  %-*s  %-*s  %s\n", widths[0], row[0], widths[1], row[1], widths[2], row[2], widths[3], row[3], row[4])
	}
	return b.String()
}

// Delivery writes one delivery: what was sent, what came back, and each try.
func Delivery(w io.Writer, a query.DeliveryAnswer) error {
	d := a.Delivery
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s · %s · %s\n%s\n", d.ID, item(d), response(d), a.App)
	if d.SentAt != nil {
		b.WriteString("\nSent      " + stamp(*d.SentAt) + "\n")
	}
	if d.ResendOf != "" {
		b.WriteString("Resend of " + d.ResendOf + "\n")
	}
	if d.SessionURL != "" {
		b.WriteString("Session   " + d.SessionURL + "\n")
	}
	if d.Error != "" {
		b.WriteString("Error     " + d.Error + "\n")
	}
	if r := d.Request; r != nil {
		fmt.Fprintf(&b, "\nRequest\n  %s %s\n", r.Method, r.URL)
		names := make([]string, 0, len(r.Headers))
		for name := range r.Headers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&b, "  %s: %s\n", name, r.Headers[name])
		}
		if r.Body != "" {
			b.WriteString("\n  " + strings.ReplaceAll(r.Body, "\n", "\n  ") + "\n")
		}
	}
	if r := d.Response; r != nil {
		b.WriteString("\nResponse  " + response(d) + "\n")
		if r.Body != "" {
			b.WriteString("  " + strings.ReplaceAll(r.Body, "\n", "\n  ") + "\n")
		}
	}
	if len(d.Tries) > 0 {
		b.WriteString("\nTries\n")
		for _, try := range d.Tries {
			said := codeText(try.ResponseCode)
			if try.Error != "" {
				said = strings.TrimSpace(said + " " + try.Error)
			}
			fmt.Fprintf(&b, "  %s  %s", stamp(try.At), said)
			if try.MS > 0 {
				fmt.Fprintf(&b, "  %d ms", try.MS)
			}
			b.WriteString("\n")
		}
	}
	return put(w, b.String())
}

// Sent says how a test or a resend went: the answer, and the session it started when the receiver named one.
func Sent(w io.Writer, lead string, d query.Delivery) error {
	var b strings.Builder
	if d.Status == "failed" {
		fmt.Fprintf(&b, "%s ✕ %s", lead, response(d))
		if d.Error != "" && d.ResponseCode != 0 {
			b.WriteString(": " + d.Error)
		}
		b.WriteString("\n")
	} else {
		fmt.Fprintf(&b, "%s ✓ %s\n", lead, response(d))
	}
	if d.SessionURL != "" {
		b.WriteString("  " + d.SessionURL + "\n")
	}
	return put(w, b.String())
}

// WebhookSaved says the webhook is saved, how its test went, and the secret when Packrat made one.
func WebhookSaved(w io.Writer, s query.WebhookSaved) error {
	var b strings.Builder
	if s.Webhook != nil {
		fmt.Fprintf(&b, "Saved the queue webhook of %s: %s, %s.\n", s.App, format(s.Webhook.Format), s.Webhook.URL)
	}
	if s.Secret != "" {
		b.WriteString("Secret   " + s.Secret + "\n  Shown once. Give it to the receiver, which checks Packrat-Signature with it.\n")
	}
	if err := put(w, b.String()); err != nil {
		return err
	}
	if s.Test != nil {
		return Sent(w, "Sent a test.", *s.Test)
	}
	return nil
}

// WebhookRemoved says the webhook is gone.
func WebhookRemoved(w io.Writer, s query.WebhookState) error {
	return put(w, "Removed the queue webhook of "+s.App+". Packrat no longer sends a request when a pull request enters its queue.\n")
}

func format(name string) string {
	if said, ok := webhookFormats[name]; ok {
		return said
	}
	return name
}

func item(d query.Delivery) string {
	if d.Test || d.Pull == 0 {
		return "test"
	}
	return fmt.Sprintf("#%d", d.Pull)
}

// response is how the receiver answered: "200 OK", "pending", or what failed when nothing answered.
func response(d query.Delivery) string {
	switch {
	case d.ResponseCode != 0:
		return codeText(d.ResponseCode)
	case d.Status == "failed" && d.Error != "":
		return "failed: " + d.Error
	case d.Status == "":
		return "pending"
	default:
		return d.Status
	}
}

func codeText(code int) string {
	if code == 0 {
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s", code, http.StatusText(code)))
}

// QueueWebhookJSON writes the API's answer as it was read.
func QueueWebhookJSON(w io.Writer, s query.WebhookState) error { return putJSON(w, s) }

// DeliveriesJSON writes the API's answer as it was read.
func DeliveriesJSON(w io.Writer, d query.Deliveries) error { return putJSON(w, d) }

// DeliveryJSON writes the API's answer as it was read.
func DeliveryJSON(w io.Writer, a query.DeliveryAnswer) error { return putJSON(w, a) }

// WebhookSavedJSON writes the API's answer as it was read.
func WebhookSavedJSON(w io.Writer, s query.WebhookSaved) error { return putJSON(w, s) }
