package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/notifications/contract"
)

type NotificationIDInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"`
}
type DestinationWriteInput struct {
	NotificationIDInput
	IfMatch     string `header:"If-Match" required:"false"`
	IfNoneMatch string `header:"If-None-Match" required:"false"`
	Body        contract.DestinationConfig
}
type NotificationTestInput struct {
	NotificationIDInput
	Body contract.TestInput
}
type ReplayNotificationInput struct {
	NotificationIDInput
	Body contract.ReplayInput
}
type BrowserPreferenceInput struct {
	IdentityInput
	Body contract.BrowserPreferences
}
type BrowserSubscriptionInput struct {
	NotificationIDInput
	Body contract.BrowserRegistration
}
type NotificationRetryInput struct {
	NotificationIDInput
	Body contract.RetryInput
}

type destinationOutput struct {
	CacheControl string `header:"Cache-Control"`
	ETag         string `header:"ETag"`
	Body         contract.Destination
}

func notificationCall[T any](ctx context.Context, cfg Config, verifier *auth.Verifier, client *http.Client, target *url.URL, method, authorization string, input any) (*connectionOutput[T], error) {
	if err := authorizeAdmin(ctx, cfg, verifier, authorization); err != nil {
		return nil, err
	}
	return requestService[T](ctx, client, cfg, target, method, input, nil, "Notifications")
}
func personalNotification[T any](ctx context.Context, cfg Config, verifier *auth.Verifier, client *http.Client, target *url.URL, method, authorization string, input any) (*connectionOutput[T], error) {
	p, err := verifier.Verify(ctx, authorization)
	if err != nil || p.Subject == "" {
		return nil, huma.Error401Unauthorized("Valid bearer token required")
	}
	headers := http.Header{}
	headers.Set("X-Cask-Subject", p.Subject)
	return requestService[T](ctx, client, cfg, target, method, input, headers, "Notifications")
}
func registerNotifications(hapi huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Notifications"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 404, 409, 412, 422, 428, 503}, MaxBodyBytes: 8192}
	}
	browser := base.JoinPath("v1", "browser")
	huma.Register(hapi, op("get-browser-alerts", "GET", "/api/v1/browser-alerts", "Get personal notification preferences and registered browser IDs"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.BrowserOverview], error) {
		return personalNotification[contract.BrowserOverview](ctx, cfg, verifier, client, browser, "GET", i.Authorization, nil)
	})
	huma.Register(hapi, op("put-browser-alerts", "PUT", "/api/v1/browser-alerts", "Choose alerts for your own requests"), func(ctx context.Context, i *BrowserPreferenceInput) (*connectionOutput[contract.Ack], error) {
		return personalNotification[contract.Ack](ctx, cfg, verifier, client, browser, "PUT", i.Authorization, i.Body)
	})
	huma.Register(hapi, op("register-browser", "PUT", "/api/v1/browser-alerts/{id}", "Subscribe a browser to your own request alerts"), func(ctx context.Context, i *BrowserSubscriptionInput) (*connectionOutput[contract.Ack], error) {
		return personalNotification[contract.Ack](ctx, cfg, verifier, client, browser.JoinPath(i.ID), "PUT", i.Authorization, i.Body)
	})
	huma.Register(hapi, op("remove-browser", "DELETE", "/api/v1/browser-alerts/{id}", "Unsubscribe one of your browsers"), func(ctx context.Context, i *NotificationIDInput) (*connectionOutput[contract.Ack], error) {
		return personalNotification[contract.Ack](ctx, cfg, verifier, client, browser.JoinPath(i.ID), "DELETE", i.Authorization, nil)
	})
	huma.Register(hapi, op("get-notifications", "GET", "/api/v1/notifications", "List notification destinations and delivery history"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.NotificationOverview], error) {
		return notificationCall[contract.NotificationOverview](ctx, cfg, verifier, client, base.JoinPath("v1", "overview"), "GET", i.Authorization, nil)
	})
	huma.Register(hapi, op("put-notification-destination", "PUT", "/api/v1/notification-destinations/{id}", "Create or update a notification destination; credentials are write-only"), func(ctx context.Context, i *DestinationWriteInput) (*destinationOutput, error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision := 0
		if i.IfNoneMatch == "*" && i.IfMatch == "" {
			// Create only if the supplied UUID does not exist.
		} else if i.IfNoneMatch == "" && strings.HasPrefix(i.IfMatch, `"rev-`) && strings.HasSuffix(i.IfMatch, `"`) {
			parsed, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(i.IfMatch, `"rev-`), `"`))
			if err != nil || parsed < 1 {
				return nil, huma.Error400BadRequest("Invalid If-Match validator")
			}
			revision = parsed
		} else {
			return nil, huma.Error428PreconditionRequired("Use If-None-Match: * to create or If-Match: \"rev-N\" to edit")
		}
		result, err := requestService[contract.Destination](ctx, client, cfg, base.JoinPath("v1", "destinations", i.ID), "PUT", contract.DestinationInput{DestinationConfig: i.Body, Revision: revision}, nil, "Notifications")
		if err != nil {
			return nil, err
		}
		return &destinationOutput{CacheControl: "no-store", ETag: `"rev-` + strconv.Itoa(result.Body.Revision) + `"`, Body: result.Body}, nil
	})
	withStatus := func(o huma.Operation, status int) huma.Operation { o.DefaultStatus = status; return o }
	huma.Register(hapi, withStatus(op("replay-notification", "PUT", "/api/v1/notification-replays/{id}", "Replay one delivered event to its unchanged destination using a new UUIDv7"), 202), func(ctx context.Context, i *ReplayNotificationInput) (*struct{}, error) {
		_, err := notificationCall[contract.Ack](ctx, cfg, verifier, client, base.JoinPath("v1", "replays", i.ID), "PUT", i.Authorization, i.Body)
		return nil, err
	})
	huma.Register(hapi, withStatus(op("remove-notification-destination", "DELETE", "/api/v1/notification-destinations/{id}", "Remove a destination and cancel its undelivered jobs"), 204), func(ctx context.Context, i *NotificationIDInput) (*struct{}, error) {
		_, err := notificationCall[contract.Ack](ctx, cfg, verifier, client, base.JoinPath("v1", "destinations", i.ID), "DELETE", i.Authorization, nil)
		return nil, err
	})
	huma.Register(hapi, withStatus(op("put-notification-test", "PUT", "/api/v1/notification-tests/{id}", "Queue one test message using a client-generated UUIDv7"), 202), func(ctx context.Context, i *NotificationTestInput) (*struct{}, error) {
		_, err := notificationCall[contract.Ack](ctx, cfg, verifier, client, base.JoinPath("v1", "tests", i.ID), "PUT", i.Authorization, i.Body)
		return nil, err
	})
	huma.Register(hapi, withStatus(op("retry-notification-delivery", "PUT", "/api/v1/notification-deliveries/{id}/retry", "Retry a failed delivery to an unchanged destination"), 202), func(ctx context.Context, i *NotificationRetryInput) (*struct{}, error) {
		_, err := notificationCall[contract.Ack](ctx, cfg, verifier, client, base.JoinPath("v1", "deliveries", i.ID, "retry"), "PUT", i.Authorization, i.Body)
		return nil, err
	})
}
