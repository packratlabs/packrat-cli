package query

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Webhook is the request Packrat sends when a pull request enters an app's queue. Format is claude_code or json,
// and SecretHint the last four characters of its secret.
type Webhook struct {
	Format     string    `json:"format"`
	URL        string    `json:"url"`
	SecretHint string    `json:"secret_hint"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Delivery is one request the webhook sent: for a pull request, or a test. Status is pending, received or failed.
// Request, Response and Tries are in the answer about one delivery only.
type Delivery struct {
	ID           string            `json:"id"`
	Pull         int               `json:"pull,omitempty"`
	Test         bool              `json:"test"`
	Status       string            `json:"status"`
	ResponseCode int               `json:"response_code,omitempty"`
	Error        string            `json:"error,omitempty"`
	Attempts     int               `json:"attempts,omitempty"`
	SentAt       *time.Time        `json:"sent_at,omitempty"`
	SessionURL   string            `json:"session_url,omitempty"`
	ResendOf     string            `json:"resend_of,omitempty"`
	Request      *DeliveryRequest  `json:"request,omitempty"`
	Response     *DeliveryResponse `json:"response,omitempty"`
	Tries        []Try             `json:"tries,omitempty"`
}

// DeliveryRequest is what Packrat sent, with the secret cut to its last four characters.
type DeliveryRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// DeliveryResponse is what the receiver answered, cut at 4 KB.
type DeliveryResponse struct {
	Body string `json:"body"`
}

// Try is one attempt at a delivery.
type Try struct {
	At           time.Time `json:"at"`
	ResponseCode int       `json:"response_code,omitempty"`
	MS           int       `json:"ms,omitempty"`
	Error        string    `json:"error,omitempty"`
}

// WebhookState is the answer of GET /queue/webhook: the webhook, or none, and the last 30 days of deliveries.
type WebhookState struct {
	App        string     `json:"app"`
	Webhook    *Webhook   `json:"webhook"`
	Deliveries []Delivery `json:"deliveries"`
}

// WebhookSettings is what PUT /queue/webhook takes. A json webhook with no secret gets one Packrat makes.
type WebhookSettings struct {
	Format string `json:"format"`
	URL    string `json:"url"`
	Secret string `json:"secret,omitempty"`
}

// WebhookSaved is the answer of PUT /queue/webhook: the webhook, the test it sent, and the secret when Packrat
// made it, which is said this once.
type WebhookSaved struct {
	App     string    `json:"app"`
	Webhook *Webhook  `json:"webhook"`
	Test    *Delivery `json:"test"`
	Secret  string    `json:"secret,omitempty"`
}

// DeliveryAnswer is the answer about one delivery: a test, a resend, or one asked for by its id.
type DeliveryAnswer struct {
	App      string   `json:"app"`
	Delivery Delivery `json:"delivery"`
}

// Deliveries is the answer of GET /queue/webhook/deliveries.
type Deliveries struct {
	App        string     `json:"app"`
	Deliveries []Delivery `json:"deliveries"`
}

// QueueWebhook reads the app's webhook and its recent deliveries.
func (c Client) QueueWebhook(ctx context.Context, where Where) (WebhookState, error) {
	var state WebhookState
	if err := c.get(ctx, "/queue/webhook"+query(where.values()), &state); err != nil {
		return WebhookState{}, err
	}
	if state.Deliveries == nil {
		state.Deliveries = []Delivery{}
	}
	return state, nil
}

// SetQueueWebhook saves the app's webhook, which sends a test.
func (c Client) SetQueueWebhook(ctx context.Context, where Where, settings WebhookSettings) (WebhookSaved, error) {
	payload, err := json.Marshal(settings) // #nosec G117 -- the secret goes to Packrat, which is what this request is for
	if err != nil {
		return WebhookSaved{}, fmt.Errorf("writing the webhook: %w", err)
	}
	body, err := c.send(ctx, "PUT", "/queue/webhook"+query(where.values()), "text/plain", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		return WebhookSaved{}, err
	}
	var saved WebhookSaved
	return saved, decode(c.BaseURL, body, &saved)
}

// RemoveQueueWebhook stops the app's webhook.
func (c Client) RemoveQueueWebhook(ctx context.Context, where Where) (WebhookState, error) {
	body, err := c.send(ctx, "DELETE", "/queue/webhook"+query(where.values()), "", "application/json", nil)
	if err != nil {
		return WebhookState{}, err
	}
	var state WebhookState
	return state, decode(c.BaseURL, body, &state)
}

// TestQueueWebhook sends a test delivery and says how the receiver answered.
func (c Client) TestQueueWebhook(ctx context.Context, where Where) (DeliveryAnswer, error) {
	return c.delivery(ctx, "POST", "/queue/webhook/test", where)
}

// QueueDeliveries lists the webhook's deliveries of the last 30 days, newest first.
func (c Client) QueueDeliveries(ctx context.Context, where Where) (Deliveries, error) {
	var list Deliveries
	if err := c.get(ctx, "/queue/webhook/deliveries"+query(where.values()), &list); err != nil {
		return Deliveries{}, err
	}
	if list.Deliveries == nil {
		list.Deliveries = []Delivery{}
	}
	return list, nil
}

// QueueDelivery reads one delivery, with its request, response and tries.
func (c Client) QueueDelivery(ctx context.Context, where Where, id string) (DeliveryAnswer, error) {
	return c.delivery(ctx, "GET", "/queue/webhook/deliveries/"+url.PathEscape(id), where)
}

// ResendQueueDelivery sends a delivery's request again, as a new delivery.
func (c Client) ResendQueueDelivery(ctx context.Context, where Where, id string) (DeliveryAnswer, error) {
	return c.delivery(ctx, "POST", "/queue/webhook/deliveries/"+url.PathEscape(id)+"/resend", where)
}

func (c Client) delivery(ctx context.Context, method, path string, where Where) (DeliveryAnswer, error) {
	body, err := c.send(ctx, method, path+query(where.values()), "", "application/json", nil)
	if err != nil {
		return DeliveryAnswer{}, err
	}
	var answer DeliveryAnswer
	return answer, decode(c.BaseURL, body, &answer)
}
