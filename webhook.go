package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/packratlabs/packrat-cli/internal/query"
	"github.com/packratlabs/packrat-cli/internal/report"
)

const webhookUsage = "packrat queue webhook: specify a command: set, test, deliveries, resend or remove, or none to see it. Run packrat help queue webhook for details.\n"

type webhookFlags struct {
	format, url string
	secretStdin bool
	asJSON      bool
}

// queueWebhook is the app's queue webhook: the request Packrat sends when a pull request enters its queue.
func queueWebhook(w world, where query.Where, words []string, f webhookFlags, stdout, stderr io.Writer) int {
	switch {
	case len(words) == 0:
		return webhookShow(w, where, f.asJSON, stdout, stderr)
	case words[0] == "set" && len(words) == 1:
		return webhookSet(w, where, f, stdout, stderr)
	case words[0] == "test" && len(words) == 1:
		return webhookSend(w, where, "queue webhook test", "", f.asJSON, stdout, stderr)
	case words[0] == "deliveries" && len(words) == 1:
		return webhookDeliveries(w, where, f.asJSON, stdout, stderr)
	case words[0] == "deliveries" && len(words) == 2:
		return webhookDelivery(w, where, words[1], f.asJSON, stdout, stderr)
	case words[0] == "resend" && len(words) == 2:
		return webhookSend(w, where, "queue webhook resend", words[1], f.asJSON, stdout, stderr)
	case words[0] == "remove" && len(words) == 1:
		return webhookRemove(w, where, f.asJSON, stdout, stderr)
	default:
		return say(stderr, webhookUsage, exitUsage)
	}
}

func webhookShow(w world, where query.Where, asJSON bool, stdout, stderr io.Writer) int {
	const name = "queue webhook"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	state, err := client.QueueWebhook(context.Background(), where)
	if err != nil {
		return fail(stderr, name, name+" --app %s", err)
	}
	write := report.QueueWebhook
	if asJSON {
		write = report.QueueWebhookJSON
	}
	if err := write(stdout, state); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

// webhookSet saves the webhook, which sends a test. The secret is read from stdin, never from a flag, so it stays
// out of the shell's history: piped with --secret-stdin, or typed at a prompt that does not echo it. A json webhook
// given none gets one Packrat makes, which it says once.
func webhookSet(w world, where query.Where, f webhookFlags, stdout, stderr io.Writer) int {
	const name = "queue webhook set"
	formats := map[string]string{"claude-code": "claude_code", "claude_code": "claude_code", "json": "json"}
	format, known := formats[strings.ToLower(strings.TrimSpace(f.format))]
	if !known {
		return say(stderr, "packrat "+name+": --format is claude-code or json\n", exitUsage)
	}
	if !strings.HasPrefix(f.url, "https://") {
		return say(stderr, "packrat "+name+": --url is the receiver's https:// address, such as the fire URL of a Claude Code task's API trigger\n", exitUsage)
	}
	var secret string
	switch {
	case f.secretStdin:
		text, err := io.ReadAll(w.stdin)
		if err != nil {
			return say(stderr, fmt.Sprintf("packrat %s: reading the secret: %v\n", name, err), exitUsage)
		}
		secret = strings.TrimSpace(string(text))
	case w.terminal:
		prompt := "Paste the secret (the task's token, sk-ant-oat01-…), then press Enter: "
		if format == "json" {
			prompt = "Paste the secret Packrat signs with, or press Enter to have one made: "
		}
		if _, err := io.WriteString(stderr, prompt); err != nil {
			return exitFailed
		}
		restore := func() {}
		if w.hide != nil {
			restore = w.hide()
		}
		line, err := bufio.NewReader(w.stdin).ReadString('\n')
		restore()
		fmt.Fprintln(stderr) //nolint:errcheck // the Enter the hidden prompt did not echo
		if err != nil && err != io.EOF {
			return say(stderr, fmt.Sprintf("packrat %s: reading the secret: %v\n", name, err), exitUsage)
		}
		secret = strings.TrimSpace(line)
	}
	if secret == "" && format == "claude_code" {
		return say(stderr, "packrat "+name+": a Claude Code task needs its token: pipe it in with --secret-stdin\n", exitUsage)
	}
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	saved, err := client.SetQueueWebhook(context.Background(), where, query.WebhookSettings{Format: format, URL: f.url, Secret: secret})
	if err != nil {
		return fail(stderr, name, name+" --app %s", err)
	}
	write := report.WebhookSaved
	if f.asJSON {
		write = report.WebhookSavedJSON
	}
	if err := write(stdout, saved); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	if saved.Test != nil && saved.Test.Status == "failed" {
		return say(stderr, "packrat "+name+": the webhook is saved, but its test failed. Fix it, then run: packrat queue webhook test\n", exitFailed)
	}
	return exitOK
}

// webhookSend sends a test, or with an id a delivery's request again, and says how the receiver answered.
func webhookSend(w world, where query.Where, name, id string, asJSON bool, stdout, stderr io.Writer) int {
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	var answer query.DeliveryAnswer
	lead := "Sent a test."
	if id == "" {
		answer, err = client.TestQueueWebhook(context.Background(), where)
	} else {
		answer, err = client.ResendQueueDelivery(context.Background(), where, id)
		lead = fmt.Sprintf("Sent %s, a resend of %s.", answer.Delivery.ID, id)
	}
	if err != nil {
		return fail(stderr, name, name+" --app %s", err)
	}
	if asJSON {
		err = report.DeliveryJSON(stdout, answer)
	} else {
		err = report.Sent(stdout, lead, answer.Delivery)
	}
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	if answer.Delivery.Status == "failed" {
		return exitFailed
	}
	return exitOK
}

func webhookDeliveries(w world, where query.Where, asJSON bool, stdout, stderr io.Writer) int {
	const name = "queue webhook deliveries"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	list, err := client.QueueDeliveries(context.Background(), where)
	if err != nil {
		return fail(stderr, name, name+" --app %s", err)
	}
	write := report.Deliveries
	if asJSON {
		write = report.DeliveriesJSON
	}
	if err := write(stdout, list); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

func webhookDelivery(w world, where query.Where, id string, asJSON bool, stdout, stderr io.Writer) int {
	const name = "queue webhook deliveries"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	answer, err := client.QueueDelivery(context.Background(), where, id)
	if err != nil {
		return fail(stderr, name, name+" "+id+" --app %s", err)
	}
	write := report.Delivery
	if asJSON {
		write = report.DeliveryJSON
	}
	if err := write(stdout, answer); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

func webhookRemove(w world, where query.Where, asJSON bool, stdout, stderr io.Writer) int {
	const name = "queue webhook remove"
	client, err := newClient(w)
	if err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitUsage)
	}
	state, err := client.RemoveQueueWebhook(context.Background(), where)
	if err != nil {
		return fail(stderr, name, name+" --app %s", err)
	}
	write := report.WebhookRemoved
	if asJSON {
		write = report.QueueWebhookJSON
	}
	if err := write(stdout, state); err != nil {
		return say(stderr, fmt.Sprintf("packrat %s: %v\n", name, err), exitFailed)
	}
	return exitOK
}

// hideTyping turns the terminal's echo off with stty. Where there is no stty, the secret is echoed as it is typed.
func hideTyping() func() {
	quiet := exec.Command("stty", "-echo") // #nosec G204 -- a fixed command
	quiet.Stdin = os.Stdin
	if quiet.Run() != nil {
		return func() {}
	}
	return func() {
		loud := exec.Command("stty", "echo") // #nosec G204 -- a fixed command
		loud.Stdin = os.Stdin
		_ = loud.Run()
	}
}
