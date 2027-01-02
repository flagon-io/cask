package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/vpnroute"
	"github.com/flagon-io/cask/services/vpn/contract"
)

type vpnRead struct {
	IdentityInput
	Locations bool `query:"locations" doc:"Include bundled provider location suggestions for initial setup."`
}

type vpnWrite struct {
	IdentityInput
	RawBody []byte `contentType:"application/json"`
}
type vpnCheck struct {
	IdentityInput
	RawBody []byte `contentType:"application/json"`
}

func registerVPN(api huma.API, cfg Config, v *auth.Verifier, c *http.Client) {
	op := func(id, method, suffix, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/vpn" + suffix, Tags: []string{"VPN"}, Summary: summary, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 409, 412, 422, 503}, MaxBodyBytes: 128 << 10, DefaultStatus: 200, SkipValidateBody: true}
	}
	call := func(ctx context.Context, raw, method, suffix string, body any) (*connectionOutput[contract.VPNStatus], error) {
		if err := authorizeAdmin(ctx, cfg, v, raw); err != nil {
			return nil, err
		}
		// Huma's normal JSON validation can include the entire invalid body in
		// errors. Decode credential-bearing requests here after authorization.
		if raw, ok := body.([]byte); ok {
			if method == "PUT" {
				body = new(contract.VPNSave)
			} else {
				body = new(contract.VPNAction)
			}
			if json.Unmarshal(raw, body) != nil {
				return nil, huma.Error400BadRequest("Invalid VPN request. Include all traffic settings.")
			}
		}
		if !vpnroute.Managed() {
			if method != "GET" {
				return nil, huma.Error409Conflict("Enable the managed VPN service first.")
			}
			return &connectionOutput[contract.VPNStatus]{CacheControl: "no-store", Body: contract.VPNStatus{State: "external", Settings: contract.Settings{Protocol: "wireguard", Routes: contract.VPNRoutes{Torrents: "paused"}}}}, nil
		}
		target, _ := url.Parse(vpnroute.Gateway + "/v1/vpn" + suffix)
		gateway := cfg
		gateway.InternalToken = os.Getenv("CASK_VPN_TOKEN")
		return requestService[contract.VPNStatus](ctx, c, gateway, target, method, body, http.Header{"X-Cask-Admin": {"true"}}, "VPN")
	}
	huma.Register(api, op("get-vpn", "GET", "", "Get managed VPN status and available providers"), func(ctx context.Context, i *vpnRead) (*connectionOutput[contract.VPNStatus], error) {
		suffix := ""
		if i.Locations {
			suffix = "?locations=true"
		}
		return call(ctx, i.Authorization, "GET", suffix, nil)
	})
	huma.Register(api, op("save-vpn", "PUT", "", "Configure the VPN gateway and protected traffic"), func(ctx context.Context, i *vpnWrite) (*connectionOutput[contract.VPNStatus], error) {
		return call(ctx, i.Authorization, "PUT", "", i.RawBody)
	})
	huma.Register(api, op("check-vpn", "POST", "/check", "Reconnect or test the VPN kill switch"), func(ctx context.Context, i *vpnCheck) (*connectionOutput[contract.VPNStatus], error) {
		return call(ctx, i.Authorization, "POST", "/check", i.RawBody)
	})
	paths := api.OpenAPI().Paths
	for operation, model := range map[*huma.Operation]any{
		paths["/api/v1/vpn"].Put:        contract.VPNSave{},
		paths["/api/v1/vpn/check"].Post: contract.VPNAction{},
	} {
		operation.RequestBody.Required = true
		operation.RequestBody.Content["application/json"].Schema = api.OpenAPI().Components.Schemas.Schema(reflect.TypeOf(model), true, "")
	}
}
