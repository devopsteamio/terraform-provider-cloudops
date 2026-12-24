package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// Org API tokens the control-plane fake accepts. Obviously fake values in the
// real format (cpt_ + 36 base62 characters).
const (
	// CPWriteToken carries listings:read and listings:write.
	CPWriteToken = "cpt_FAKEwriteTOKEN000000000000000000000"
	// CPReadToken carries listings:read only.
	CPReadToken = "cpt_FAKEreadTOKEN0000000000000000000000"
)

// listingFields is the token-facing listing allowlist (LISTING_FIELDS in the
// control plane's api-tokens shapes): what a token caller may ever see.
var listingFields = []string{
	"id", "status", "pauseReason", "title", "description", "locationCountry", "locationCity",
	"pricePerDayCents", "currency", "bandwidthCapGbMonth", "cryptoMiningAllowed", "allowReimage",
	"allowDiskWipe", "cpuModel", "cpuCores", "cpuGhz", "ramGb", "ramType", "uplinkMbps", "downlinkMbps",
	"hostKind", "virtualizationPlatform", "nestedVirtualization", "oneTimeOnly", "maxTermDays",
	"delistAfterRental", "spot", "sshHost", "sshPort", "sshUser", "sshValidationState",
	"sshValidationError", "sshValidatedAt", "publishedAt", "lastVerifiedAt", "createdAt", "updatedAt",
}

// updatableFields are what listings.update accepts.
var updatableFields = map[string]bool{
	"title": true, "description": true, "locationCountry": true, "locationCity": true,
	"pricePerDayCents": true, "currency": true, "bandwidthCapGbMonth": true, "cryptoMiningAllowed": true,
	"hostKind": true, "oneTimeOnly": true, "maxTermDays": true, "delistAfterRental": true, "spot": true,
}

// ControlPlane is an in-memory imitation of the control-plane token API for
// marketplace listings and provider SSH keys: Bearer cpt_ auth with scopes,
// the {error, code} envelope, the allowlisted response shapes, and the
// listing state rules the provider has to live with (draft → active ↔ paused,
// rented guards, publish preconditions).
type ControlPlane struct {
	*httptest.Server
	mu       sync.Mutex
	listings map[string]map[string]any
	// internal holds what the real server stores but never answers to a token
	// (the SSH credential, the owning org, turnover findings): the fake keeps
	// them on the row so a test can prove they never leak.
	internal map[string]map[string]any
	keys     map[string]map[string]any
	// PayoutsEnabled models the org's Stripe Connect state; publish needs it.
	PayoutsEnabled bool
	// Calls counts requests by "<METHOD> <route id>", e.g. "POST listings.publish".
	Calls map[string]int
	// writes counts requests to routes that change something (any write route).
	writes int
}

// NewControlPlane starts a control-plane fake. Callers must Close() it.
func NewControlPlane() *ControlPlane {
	cp := &ControlPlane{
		listings:       map[string]map[string]any{},
		internal:       map[string]map[string]any{},
		keys:           map[string]map[string]any{},
		PayoutsEnabled: true,
		Calls:          map[string]int{},
	}
	cp.Server = httptest.NewServer(http.HandlerFunc(cp.route))
	return cp
}

// ProviderConfig renders a provider block that configures ONLY the control
// plane (no tenant endpoint/token), with the given org API token.
func (cp *ControlPlane) ProviderConfig(token string) string {
	return fmt.Sprintf(`
provider "cloudops" {
  control_plane_endpoint = %q
  control_plane_token    = %q
}
`, cp.URL, token)
}

// SetStatus moves a listing the way the platform would (a booking, the
// reachability probe, a turnover check). pauseReason "" clears it.
func (cp *ControlPlane) SetStatus(id, status, pauseReason string) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	l := cp.listings[id]
	if l == nil {
		return
	}
	l["status"] = status
	if pauseReason == "" {
		l["pauseReason"] = nil
	} else {
		l["pauseReason"] = pauseReason
	}
	if status == "rented" {
		cp.internal[id]["hadRentals"] = true
	}
}

// SeedListing stores an existing listing as the platform holds it (a row in
// the token-facing field names, storage/gpu under storageJson/gpuJson), the
// way a listing made in the console looks to a later `terraform import`.
// Fields it leaves out take the values a new listing has.
func (cp *ControlPlane) SeedListing(row map[string]any) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	l := map[string]any{
		"status": "draft", "pauseReason": nil, "description": nil, "locationCity": nil, "currency": "USD",
		"bandwidthCapGbMonth": nil, "cryptoMiningAllowed": false, "allowReimage": false, "allowDiskWipe": false,
		"cpuModel": nil, "cpuCores": nil, "cpuGhz": nil, "ramGb": nil, "ramType": nil, "uplinkMbps": nil,
		"downlinkMbps": nil, "hostKind": "bare_metal", "virtualizationPlatform": nil, "nestedVirtualization": nil,
		"oneTimeOnly": false, "maxTermDays": nil, "delistAfterRental": false, "spot": false, "sshPort": 22.0,
		"sshValidationState": "ok", "sshValidationError": nil, "publishedAt": nil, "lastVerifiedAt": nil,
		"createdAt": "2026-01-01T00:00:00.000Z", "updatedAt": "2026-01-01T00:00:00.000Z",
		"storageJson": []any{}, "gpuJson": []any{},
	}
	for k, v := range row {
		l[k] = v
	}
	id := l["id"].(string)
	cp.internal[id] = map[string]any{"sshCredEncrypted": "enc:seeded", "providerOrgId": "fake-org"}
	for k, v := range cp.internal[id] {
		l[k] = v
	}
	cp.listings[id] = l
}

// SeedKey stores an existing provider SSH key (id, name, publicKey, fingerprint).
func (cp *ControlPlane) SeedKey(row map[string]any) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	k := map[string]any{"createdAt": "2026-01-01T00:00:00.000Z", "privateKey": "seeded"}
	for key, v := range row {
		k[key] = v
	}
	cp.keys[k["id"].(string)] = k
}

// Listing returns a copy of the stored row, internal fields included, or nil.
func (cp *ControlPlane) Listing(id string) map[string]any {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	l := cp.listings[id]
	if l == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range l {
		out[k] = v
	}
	return out
}

// ListingIDs lists stored listing ids, delisted ones included, sorted.
func (cp *ControlPlane) ListingIDs() []string {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	var ids []string
	for id := range cp.listings {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// KeyCount reports how many provider SSH keys are stored.
func (cp *ControlPlane) KeyCount() int {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return len(cp.keys)
}

// WriteCount returns how many requests went to a route that changes something.
func (cp *ControlPlane) WriteCount() int {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return cp.writes
}

// CallCount returns how often a route was called ("POST listings.publish").
func (cp *ControlPlane) CallCount(key string) int {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return cp.Calls[key]
}

func cpErr(w http.ResponseWriter, status int, code, msg string) {
	body := map[string]string{"error": msg}
	if code != "" {
		body["code"] = code
	}
	writeJSON(w, status, body)
}

type cpRoute struct {
	id    string
	write bool
	args  []string
}

// match maps a request to a token route id, or "" when the method and path do
// not take a token (403 TOKEN_NOT_ACCEPTED, as the real middleware answers).
func match(method, path string) cpRoute {
	p := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case method == http.MethodGet && path == "/api/marketplace/provider/listings":
		return cpRoute{id: "listings.list"}
	case len(p) == 3 && p[0] == "api" && p[1] == "marketplace" && p[2] == "listings" && method == http.MethodPost:
		return cpRoute{id: "listings.create", write: true}
	case len(p) == 4 && p[2] == "listings" && p[0] == "api" && p[1] == "marketplace":
		switch method {
		case http.MethodGet:
			return cpRoute{id: "listings.get", args: p[3:]}
		case http.MethodPatch:
			return cpRoute{id: "listings.update", write: true, args: p[3:]}
		case http.MethodDelete:
			return cpRoute{id: "listings.delete", write: true, args: p[3:]}
		}
	case len(p) == 5 && p[2] == "listings" && p[0] == "api" && p[1] == "marketplace" && method == http.MethodPost:
		switch p[4] {
		case "pause", "publish", "verify", "validate-ssh":
			return cpRoute{id: "listings." + p[4], write: true, args: p[3:4]}
		}
	case path == "/api/marketplace/ssh-keys" && method == http.MethodGet:
		return cpRoute{id: "ssh-keys.list"}
	case path == "/api/marketplace/ssh-keys" && method == http.MethodPost:
		return cpRoute{id: "ssh-keys.create", write: true}
	case len(p) == 4 && p[2] == "ssh-keys" && p[0] == "api" && p[1] == "marketplace" && method == http.MethodDelete:
		return cpRoute{id: "ssh-keys.delete", write: true, args: p[3:]}
	}
	return cpRoute{}
}

func (cp *ControlPlane) route(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	auth := r.Header.Get("Authorization")
	tok := strings.TrimPrefix(auth, "Bearer ")
	if tok != CPWriteToken && tok != CPReadToken {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		cpErr(w, http.StatusUnauthorized, "TOKEN_INVALID", "The API token is invalid, revoked or expired.")
		return
	}
	rt := match(r.Method, strings.TrimRight(r.URL.Path, "/"))
	if rt.id == "" {
		cpErr(w, http.StatusForbidden, "TOKEN_NOT_ACCEPTED", "This route does not accept an API token.")
		return
	}
	if rt.write && tok != CPWriteToken {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="listings:write"`)
		cpErr(w, http.StatusForbidden, "INSUFFICIENT_SCOPE", "This token cannot change listings (needs listings:write).")
		return
	}

	cp.mu.Lock()
	defer cp.mu.Unlock()
	cp.Calls[r.Method+" "+rt.id]++
	if rt.write {
		cp.writes++
	}

	var body map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPatch {
		if r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				cpErr(w, http.StatusBadRequest, "", "Invalid JSON")
				return
			}
		}
	}
	if body == nil {
		body = map[string]any{}
	}

	switch rt.id {
	case "listings.list":
		out := []map[string]any{}
		ids := make([]string, 0, len(cp.listings))
		for id := range cp.listings {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			if cp.listings[id]["status"] != "delisted" {
				out = append(out, shapeListing(cp.listings[id]))
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"listings": out})
	case "listings.get":
		l := cp.listings[rt.args[0]]
		if l == nil {
			cpErr(w, http.StatusNotFound, "LISTING_NOT_FOUND", "Listing not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"listing": shapeListing(l)})
	case "listings.create":
		cp.createListing(w, body)
	case "listings.update":
		cp.updateListing(w, rt.args[0], body)
	case "listings.delete":
		l := cp.listings[rt.args[0]]
		if l == nil {
			cpErr(w, http.StatusNotFound, "LISTING_NOT_FOUND", "Listing not found")
			return
		}
		if l["status"] == "rented" {
			cpErr(w, http.StatusBadRequest, "INVALID_STATE", "A renter is currently using this listing. Wait for the renter to release it or for the rental to end.")
			return
		}
		if cp.internal[rt.args[0]]["hadRentals"] == true {
			l["status"] = "delisted"
			writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "hardDeleted": false})
			return
		}
		delete(cp.listings, rt.args[0])
		delete(cp.internal, rt.args[0])
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "hardDeleted": true})
	case "listings.pause":
		l := cp.listings[rt.args[0]]
		if l == nil {
			cpErr(w, http.StatusNotFound, "LISTING_NOT_FOUND", "Listing not found")
			return
		}
		if l["status"] != "active" {
			cpErr(w, http.StatusBadRequest, "INVALID_STATE", fmt.Sprintf("Can only pause an active listing (currently: %v)", l["status"]))
			return
		}
		l["status"], l["pauseReason"], l["updatedAt"] = "paused", "manual", "2026-01-02T00:00:00.000Z"
		writeJSON(w, http.StatusOK, map[string]any{"listing": shapeListing(l)})
	case "listings.publish":
		cp.publishListing(w, rt.args[0])
	case "listings.verify":
		l := cp.listings[rt.args[0]]
		if l == nil {
			cpErr(w, http.StatusNotFound, "", "Listing not found")
			return
		}
		if l["status"] == "rented" {
			cpErr(w, http.StatusConflict, "LISTING_RENTED", "Listing is currently rented — verification is disabled for the rental window.")
			return
		}
		l["cpuModel"], l["cpuCores"], l["cpuGhz"], l["ramGb"] = "Fake CPU 9000", 16, 3.5, 64
		l["storageJson"] = []any{map[string]any{"type": "nvme", "sizeGb": 960, "model": "Fake NVMe"}}
		l["gpuJson"] = []any{}
		l["lastVerifiedAt"] = "2026-01-01T00:01:00.000Z"
		writeJSON(w, http.StatusOK, map[string]any{
			"detected":      map[string]any{"cpuModel": "Fake CPU 9000", "cpuCores": 16, "storage": []any{}, "gpu": []any{}, "errors": []any{}},
			"driftDetected": false,
		})
	case "listings.validate-ssh":
		l := cp.listings[rt.args[0]]
		if l == nil {
			cpErr(w, http.StatusNotFound, "LISTING_NOT_FOUND", "Listing not found")
			return
		}
		if body["trustNewHostKey"] == true {
			cpErr(w, http.StatusForbidden, "NOT_ALLOWED_WITH_TOKEN", "Accepting a changed host key is done in the console.")
			return
		}
		ok := sshReachable(l["sshHost"])
		setValidation(l, ok)
		writeJSON(w, http.StatusOK, map[string]any{"validation": validation(ok)})
	case "ssh-keys.list":
		ids := make([]string, 0, len(cp.keys))
		for id := range cp.keys {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		out := []map[string]any{}
		for _, id := range ids {
			out = append(out, shapeKey(cp.keys[id]))
		}
		writeJSON(w, http.StatusOK, map[string]any{"keys": out})
	case "ssh-keys.create":
		name, _ := body["name"].(string)
		if strings.TrimSpace(name) == "" {
			cpErr(w, http.StatusBadRequest, "INVALID", "A key name is required.")
			return
		}
		id := uuid.NewString()
		priv, _ := body["privateKey"].(string)
		k := map[string]any{
			"id": id, "name": name, "createdAt": "2026-01-01T00:00:00.000Z",
			"publicKey":   "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFAKEGENERATED" + id[:8] + " " + name,
			"fingerprint": "SHA256:fake-" + id[:8],
			// Never answered: the private half stays server-side.
			"privateKey": "generated",
		}
		if strings.TrimSpace(priv) != "" {
			k["publicKey"] = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFAKEIMPORTED" + id[:8] + " " + name
			k["privateKey"] = priv
		}
		cp.keys[id] = k
		writeJSON(w, http.StatusCreated, map[string]any{"key": shapeKey(k)})
	case "ssh-keys.delete":
		if cp.keys[rt.args[0]] == nil {
			cpErr(w, http.StatusNotFound, "NOT_FOUND", "SSH key not found")
			return
		}
		delete(cp.keys, rt.args[0])
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// sshReachable: hosts under .unreachable.test fail the SSH check.
func sshReachable(host any) bool {
	h, _ := host.(string)
	return !strings.HasSuffix(h, ".unreachable.test")
}

func validation(ok bool) map[string]any {
	v := map[string]any{"ok": ok, "sshReachable": ok, "rootOk": ok}
	if !ok {
		v["error"] = "Could not connect over SSH."
	}
	return v
}

func setValidation(l map[string]any, ok bool) {
	if ok {
		l["sshValidationState"], l["sshValidationError"], l["sshValidatedAt"] = "ok", nil, "2026-01-01T00:00:00.000Z"
	} else {
		l["sshValidationState"], l["sshValidationError"] = "failed", "Could not connect over SSH."
	}
}

func (cp *ControlPlane) createListing(w http.ResponseWriter, b map[string]any) {
	str := func(k string) string { s, _ := b[k].(string); return s }
	price, _ := b["pricePerDayCents"].(float64)
	if str("title") == "" || str("locationCountry") == "" || str("sshHost") == "" || str("sshUser") == "" ||
		(str("sshCredPlaintext") == "" && str("sshKeyId") == "") || price == 0 {
		cpErr(w, http.StatusBadRequest, "", "Missing required fields")
		return
	}
	if price < 100 {
		cpErr(w, http.StatusBadRequest, "", "Minimum price is $1.00/day")
		return
	}
	cred := str("sshCredPlaintext")
	if id := str("sshKeyId"); id != "" {
		k := cp.keys[id]
		if k == nil {
			cpErr(w, http.StatusNotFound, "NOT_FOUND", "SSH key not found")
			return
		}
		cred = k["privateKey"].(string)
	}
	port := 22.0
	if p, ok := b["sshPort"].(float64); ok {
		port = p
	}
	for _, l := range cp.listings {
		if l["status"] != "delisted" && strings.EqualFold(l["sshHost"].(string), str("sshHost")) && l["sshPort"] == port {
			cpErr(w, http.StatusConflict, "DUPLICATE_HOST", fmt.Sprintf("You already have a listing for %s:%v.", str("sshHost"), port))
			return
		}
	}
	if hk, ok := b["hostKind"]; ok && hk != "bare_metal" && hk != "virtual" {
		cpErr(w, http.StatusBadRequest, "INVALID_HOST_KIND", "hostKind must be 'bare_metal' or 'virtual'.")
		return
	}
	id := "fakelisting" + strings.ReplaceAll(uuid.NewString(), "-", "")[:13]
	l := map[string]any{
		"id": id, "status": "draft", "pauseReason": nil, "title": str("title"),
		"description": b["description"], "locationCountry": strings.ToUpper(str("locationCountry")),
		"locationCity": b["locationCity"], "pricePerDayCents": price, "currency": "USD",
		"bandwidthCapGbMonth": b["bandwidthCapGbMonth"], "cryptoMiningAllowed": orDefault(b["cryptoMiningAllowed"], false),
		"allowReimage": orDefault(b["allowReimage"], false), "allowDiskWipe": orDefault(b["allowDiskWipe"], false),
		"cpuModel": nil, "cpuCores": nil, "cpuGhz": nil, "ramGb": nil, "ramType": nil,
		"uplinkMbps": b["uplinkMbps"], "downlinkMbps": b["downlinkMbps"],
		"hostKind": orDefault(b["hostKind"], "bare_metal"), "virtualizationPlatform": nil, "nestedVirtualization": nil,
		"oneTimeOnly": orDefault(b["oneTimeOnly"], false), "maxTermDays": b["maxTermDays"],
		"delistAfterRental": orDefault(b["delistAfterRental"], false), "spot": orDefault(b["spot"], false),
		"sshHost": str("sshHost"), "sshPort": port, "sshUser": str("sshUser"),
		"publishedAt": nil, "lastVerifiedAt": nil,
		"createdAt": "2026-01-01T00:00:00.000Z", "updatedAt": "2026-01-01T00:00:00.000Z",
		"storageJson": nil, "gpuJson": nil,
	}
	ok := sshReachable(l["sshHost"])
	setValidation(l, ok)
	cp.listings[id] = l
	cp.internal[id] = map[string]any{
		"sshCredEncrypted": "enc:" + cred, "providerOrgId": "fake-org",
		"turnoverFindingsJson": map[string]any{}, "stabilityScore": 90,
	}
	// Internal columns sit on the row like the real one; shapeListing drops them.
	for k, v := range cp.internal[id] {
		l[k] = v
	}
	writeJSON(w, http.StatusCreated, map[string]any{"listing": shapeListing(l), "validation": validation(ok)})
}

func (cp *ControlPlane) updateListing(w http.ResponseWriter, id string, b map[string]any) {
	l := cp.listings[id]
	if l == nil {
		cpErr(w, http.StatusNotFound, "LISTING_NOT_FOUND", "Listing not found")
		return
	}
	onlyDelist := true
	for k := range b {
		if k != "delistAfterRental" {
			onlyDelist = false
		}
	}
	if !onlyDelist && l["status"] == "rented" {
		cpErr(w, http.StatusBadRequest, "INVALID_STATE", "A renter is currently using this listing. Wait for the renter to release it or for the rental to end.")
		return
	}
	if p, ok := b["pricePerDayCents"].(float64); ok && p < 100 {
		cpErr(w, http.StatusBadRequest, "", "Minimum price is $1.00/day")
		return
	}
	if hk, ok := b["hostKind"]; ok && hk != "bare_metal" && hk != "virtual" {
		cpErr(w, http.StatusBadRequest, "INVALID_HOST_KIND", "hostKind must be 'bare_metal' or 'virtual'.")
		return
	}
	for k, v := range b {
		if !updatableFields[k] {
			continue // the real handler reads named fields only
		}
		if k == "locationCountry" {
			v = strings.ToUpper(v.(string))
		}
		l[k] = v
	}
	l["updatedAt"] = "2026-01-02T00:00:00.000Z"
	writeJSON(w, http.StatusOK, map[string]any{"listing": shapeListing(l)})
}

func (cp *ControlPlane) publishListing(w http.ResponseWriter, id string) {
	l := cp.listings[id]
	if l == nil {
		cpErr(w, http.StatusNotFound, "LISTING_NOT_FOUND", "Listing not found")
		return
	}
	if l["status"] != "draft" && l["status"] != "paused" {
		cpErr(w, http.StatusBadRequest, "INVALID_STATE", fmt.Sprintf("Listing must be draft or paused to publish (currently: %v)", l["status"]))
		return
	}
	if l["pauseReason"] == "turnover" {
		cpErr(w, http.StatusBadRequest, "TURNOVER_BLOCKED", "This server is not clean after its last rental, so it cannot be listed yet.")
		return
	}
	if !cp.PayoutsEnabled {
		cpErr(w, http.StatusPaymentRequired, "PAYOUTS_NOT_ENABLED", "Complete Stripe Connect onboarding so we can pay you when renters book this server.")
		return
	}
	if l["sshValidationState"] != "ok" {
		cpErr(w, http.StatusBadRequest, "SSH_VALIDATION_REQUIRED", "We couldn't verify SSH access (with passwordless root) to this server.")
		return
	}
	if l["lastVerifiedAt"] == nil {
		cpErr(w, http.StatusBadRequest, "DISCOVERY_REQUIRED", "Run hardware discovery at least once before publishing so the listed specs are verified.")
		return
	}
	l["status"], l["pauseReason"] = "active", nil
	if l["publishedAt"] == nil {
		l["publishedAt"] = "2026-01-02T00:00:00.000Z"
	}
	writeJSON(w, http.StatusOK, map[string]any{"listing": shapeListing(l)})
}

func orDefault(v, d any) any {
	if v == nil {
		return d
	}
	return v
}

// shapeListing mirrors the server's listingShape: named fields only, storage
// and gpu rebuilt from their JSON columns.
func shapeListing(row map[string]any) map[string]any {
	out := map[string]any{}
	for _, f := range listingFields {
		if v, ok := row[f]; ok {
			out[f] = v
		}
	}
	if v, ok := row["storageJson"]; ok {
		out["storage"] = v
	}
	if v, ok := row["gpuJson"]; ok {
		out["gpu"] = v
	}
	return out
}

func shapeKey(k map[string]any) map[string]any {
	return map[string]any{
		"id": k["id"], "name": k["name"], "publicKey": k["publicKey"],
		"fingerprint": k["fingerprint"], "createdAt": k["createdAt"],
	}
}
