package provider

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

// marketplaceClient resolves the control-plane client from provider data for
// the cloudops_marketplace_* resources and data sources. They talk to the
// control plane with an org API token (cpt_), never to the tenant API, so a
// configuration that only manages listings needs no tenant endpoint/token.
func marketplaceClient(providerData any, diags *diag.Diagnostics) *client.MarketplaceClient {
	if providerData == nil {
		return nil
	}
	c, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T (provider bug)", providerData))
		return nil
	}
	m, err := c.Marketplace()
	if err != nil {
		diags.AddError("Control-plane API token missing", err.Error())
		return nil
	}
	return m
}

// marketplaceErrorDetail renders an API error for a diagnostic, adding what a
// token caller can do about the common refusals.
func marketplaceErrorDetail(err error) string {
	msg := err.Error()
	switch client.ErrorCode(err) {
	case "INSUFFICIENT_SCOPE":
		msg += "\n\nThis org API token is read-only. Create one with \"Change listings\" ticked " +
			"(Developers → Control-plane API tokens) to create or change listings."
	case "TOKEN_INVALID":
		msg += "\n\nThe org API token is malformed, unknown, revoked or expired (tokens last at most 90 days)."
	case "PLAN_REQUIRED":
		msg += "\n\nOrg API tokens work only for organizations on a paid plan."
	case "TOKEN_OWNER_GONE", "TOKEN_OWNER_NOT_ALLOWED":
		msg += "\n\nThe member who created this token can no longer manage listings in this organization; create a new token."
	case "PAYOUTS_NOT_ENABLED":
		msg += "\n\nPublishing needs Stripe Connect payouts, which only a person can set up in the console."
	}
	return msg
}

var (
	upperAlpha2 = regexp.MustCompile(`^[A-Z]{2}$`)
	upperAlpha3 = regexp.MustCompile(`^[A-Z]{3}$`)
)

func sortedStrings(in []string) []string {
	sort.Strings(in)
	return in
}
