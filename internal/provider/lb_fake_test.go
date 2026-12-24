package provider

// In-memory fake of the /api/load-balancers tree for the lb family tests.
// The generic fake.Server CRUD cannot express nested sub-resources, embedded
// child arrays, async status flips, or the backend's quirks (ValueError→400
// "not found", dropped ssl_certificate_id on listener create, 500 on rule
// priority collisions), so this file wires a custom handler via srv.Handle.
//
// Fidelity notes (mirrors backend/app/modules/load_balancer):
//   - POST /            requires >=1 inline listener + pool; 409 on dup name;
//                       row starts in status "provisioning".
//   - GET /{id}         advances provisioning/updating -> active, and
//                       finishes "deleting" by hard-deleting (404) — standing
//                       in for the AWX reconciler.
//   - child endpoints   400 {"detail": "... not found"} instead of 404.
//   - listener POST     silently drops ssl_certificate_id (api.py gap).
//   - pool DELETE       blocked while referenced by a listener or rule.
//   - rule priority     duplicate -> 500 IntegrityError text.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const lbTestServerID = "6a1f0c1e-2222-4444-8888-0123456789ab"

var lbTransitional = map[string]bool{"provisioning": true, "updating": true, "deleting": true}

type fLBTarget struct {
	id       string
	serverID *string
	ip       string
	port     int
	weight   int
	enabled  bool
}

type fLBRule struct {
	id        string
	name      string
	priority  int
	condType  string
	condValue string
	poolID    string
}

type fLBListener struct {
	id             string
	name           string
	port           int
	protocol       string
	sslCert        *string // stored, never rendered (write-only)
	sslKey         *string
	sslCertID      *string
	defaultPoolID  *string
	maxConnections *int
	rateLimitRPS   *int
	rateLimitBurst *int
	rules          []*fLBRule
}

type fLBPool struct {
	id          string
	name        string
	algorithm   string
	hcEnabled   bool
	hcType      string
	hcPath      *string
	hcInterval  int
	hcTimeout   int
	hcHealthy   int
	hcUnhealthy int
	hcExpected  string
	stickyOn    bool
	stickyType  *string
	stickyName  *string
	stickyTTL   *int
	connLimit   *int
	targets     []*fLBTarget
}

type fLB struct {
	id            string
	name          string
	description   *string
	serverID      string
	lbType        string
	status        string
	statusMessage *string
	bindAddress   string
	statsPort     int
	applyCount    int
	listeners     []*fLBListener
	pools         []*fLBPool
}

type lbFake struct {
	mu     sync.Mutex
	lbs    map[string]*fLB
	writes int // every request that is not a GET
}

// lbRegisterFake installs the LB tree handler on the shared fake server.
func lbRegisterFake(srv *fake.Server) *lbFake {
	f := &lbFake{lbs: map[string]*fLB{}}
	srv.Handle("/api/load-balancers/", f.route)
	return f
}

// --- test accessors ----------------------------------------------------------

func (f *lbFake) lbCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.lbs)
}

func (f *lbFake) childCounts(id string) (listeners, pools int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	lb, ok := f.lbs[id]
	if !ok {
		return -1, -1
	}
	return len(lb.listeners), len(lb.pools)
}

func (f *lbFake) listenerSSL(lbID, listenerID string) (cert, key, certID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	lb, ok := f.lbs[lbID]
	if !ok {
		return "", "", ""
	}
	for _, l := range lb.listeners {
		if l.id == listenerID {
			return lbDeref(l.sslCert), lbDeref(l.sslKey), lbDeref(l.sslCertID)
		}
	}
	return "", "", ""
}

// seedActive inserts a ready LB directly (data-source and import tests).
func (f *lbFake) seedActive(name, lbType, description string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.NewString()
	var desc *string
	if description != "" {
		desc = &description
	}
	f.lbs[id] = &fLB{
		id: id, name: name, description: desc, serverID: lbTestServerID,
		lbType: lbType, status: "active", bindAddress: "192.0.2.10", statsPort: 8404,
	}
	return id
}

// seedExported inserts an active LB as the platform holds it, from the
// configuration export's fixture shape (testdata/config_export): its pools
// with targets, listeners with rules. A listener the fixture marks
// inline_tls gets a certificate and key stored (never rendered, as in the
// API), which the export leaves out and an import must not need.
func (f *lbFake) seedExported(l map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	str := func(m map[string]any, k string) *string {
		if v, ok := m[k].(string); ok {
			return &v
		}
		return nil
	}
	num := func(m map[string]any, k string) *int {
		if v, ok := m[k].(float64); ok {
			i := int(v)
			return &i
		}
		return nil
	}
	lb := &fLB{
		id: l["id"].(string), name: l["name"].(string), description: str(l, "description"),
		serverID: l["server_id"].(string), lbType: l["lb_type"].(string), status: "active",
		bindAddress: "192.0.2.10", statsPort: *num(l, "stats_port"),
	}
	for _, raw := range l["backend_pools"].([]any) {
		p := raw.(map[string]any)
		pool := &fLBPool{
			id: p["id"].(string), name: p["name"].(string), algorithm: p["algorithm"].(string),
			hcEnabled: p["health_check_enabled"].(bool), hcType: p["health_check_type"].(string),
			hcPath: str(p, "health_check_path"), hcInterval: *num(p, "health_check_interval"),
			hcTimeout: *num(p, "health_check_timeout"), hcHealthy: *num(p, "health_check_healthy_threshold"),
			hcUnhealthy: *num(p, "health_check_unhealthy_threshold"),
			hcExpected:  p["health_check_expected_status"].(string), stickyOn: p["sticky_enabled"].(bool),
			stickyType: str(p, "sticky_type"), stickyName: str(p, "sticky_cookie_name"),
			stickyTTL: num(p, "sticky_ttl"), connLimit: num(p, "connection_limit"),
		}
		for _, rt := range p["targets"].([]any) {
			t := rt.(map[string]any)
			pool.targets = append(pool.targets, &fLBTarget{
				id: t["id"].(string), serverID: str(t, "server_id"), ip: t["ip_address"].(string),
				port: *num(t, "port"), weight: *num(t, "weight"), enabled: t["enabled"].(bool),
			})
		}
		lb.pools = append(lb.pools, pool)
	}
	for _, raw := range l["listeners"].([]any) {
		li := raw.(map[string]any)
		listener := &fLBListener{
			id: li["id"].(string), name: li["name"].(string), port: *num(li, "port"),
			protocol: li["protocol"].(string), sslCertID: str(li, "ssl_certificate_id"),
			defaultPoolID: str(li, "default_pool_id"), maxConnections: num(li, "max_connections"),
			rateLimitRPS: num(li, "rate_limit_rps"), rateLimitBurst: num(li, "rate_limit_burst"),
		}
		if li["inline_tls"].(bool) {
			cert, key := "FAKE-TLS-CERT", "FAKE-TLS-KEY"
			listener.sslCert, listener.sslKey = &cert, &key
		}
		for _, rr := range li["rules"].([]any) {
			r := rr.(map[string]any)
			listener.rules = append(listener.rules, &fLBRule{
				id: r["id"].(string), name: r["name"].(string), priority: *num(r, "priority"),
				condType: r["condition_type"].(string), condValue: r["condition_value"].(string),
				poolID: r["target_pool_id"].(string),
			})
		}
		lb.listeners = append(lb.listeners, listener)
	}
	f.lbs[lb.id] = lb
}

// listenerSecrets is every listener's stored inline certificate and key, for
// a before/after compare (rendered() never shows them, as the API does not).
func (f *lbFake) listenerSecrets() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for _, lb := range f.lbs {
		for _, l := range lb.listeners {
			out[l.id] = lbDeref(l.sslCert) + "|" + lbDeref(l.sslKey) + "|" + lbDeref(l.sslCertID)
		}
	}
	return out
}

// rendered is the LB as GET answers it (nil once gone), for before/after compares.
func (f *lbFake) rendered(id string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	lb, ok := f.lbs[id]
	if !ok {
		return nil
	}
	return lbRenderLB(lb)
}

func (f *lbFake) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes
}

func lbDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// --- routing ------------------------------------------------------------------

func (f *lbFake) route(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if r.Method != http.MethodGet {
		f.writes++
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/load-balancers"), "/")
	var seg []string
	if rest != "" {
		seg = strings.Split(rest, "/")
	}

	switch {
	case len(seg) == 0:
		f.collection(w, r)
	case len(seg) == 1:
		f.item(w, r, seg[0])
	case len(seg) == 2 && seg[1] == "apply":
		// f.mu is already held by this router.
		lb := f.lbGuard(w, seg[0])
		if lb == nil {
			return
		}
		lb.applyCount++
		lbWriteJSON(w, http.StatusOK, lbRenderLB(lb))
	case len(seg) == 2 && seg[1] == "listeners":
		f.listenerCreate(w, r, seg[0])
	case len(seg) == 2 && seg[1] == "pools":
		f.poolCreate(w, r, seg[0])
	case len(seg) == 3 && seg[1] == "listeners":
		f.listenerItem(w, r, seg[0], seg[2])
	case len(seg) == 3 && seg[1] == "pools":
		f.poolItem(w, r, seg[0], seg[2])
	case len(seg) == 4 && seg[1] == "listeners" && seg[3] == "rules":
		f.ruleCreate(w, r, seg[0], seg[2])
	case len(seg) == 4 && seg[1] == "pools" && seg[3] == "targets":
		f.targetCreate(w, r, seg[0], seg[2])
	case len(seg) == 5 && seg[1] == "listeners" && seg[3] == "rules":
		f.ruleItem(w, r, seg[0], seg[2], seg[4])
	case len(seg) == 5 && seg[1] == "pools" && seg[3] == "targets":
		f.targetItem(w, r, seg[0], seg[2], seg[4])
	default:
		lbWriteErr(w, http.StatusNotFound, "Not found")
	}
}

// lbGuard fetches an LB for a child mutation, enforcing the backend's
// ValueError semantics (400, not 404) and the transitional-state block.
func (f *lbFake) lbGuard(w http.ResponseWriter, lbID string) *fLB {
	lb, ok := f.lbs[lbID]
	if !ok {
		lbWriteErr(w, http.StatusBadRequest, "Load balancer not found")
		return nil
	}
	if lbTransitional[lb.status] {
		lbWriteErr(w, http.StatusBadRequest, "Load balancer is currently "+lb.status)
		return nil
	}
	return lb
}

// --- load balancer endpoints ---------------------------------------------------

func (f *lbFake) collection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items := []any{}
		for _, lb := range f.lbs {
			items = append(items, lbRenderLB(lb))
		}
		lbWriteJSON(w, http.StatusOK, map[string]any{"load_balancers": items})
	case http.MethodPost:
		var in struct {
			Name        string  `json:"name"`
			Description *string `json:"description"`
			ServerID    string  `json:"server_id"`
			LBType      string  `json:"lb_type"`
			StatsPort   *int    `json:"stats_port"`
			Listeners   []struct {
				Name            string `json:"name"`
				Port            int    `json:"port"`
				Protocol        string `json:"protocol"`
				DefaultPoolName string `json:"default_pool_name"`
			} `json:"listeners"`
			BackendPools []struct {
				Name string `json:"name"`
			} `json:"backend_pools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		if len(in.Listeners) == 0 || len(in.BackendPools) == 0 {
			lbWriteErr(w, http.StatusUnprocessableEntity, "listeners and backend_pools require at least 1 item")
			return
		}
		for _, existing := range f.lbs {
			if existing.name == in.Name {
				lbWriteErr(w, http.StatusConflict, fmt.Sprintf("Load balancer '%s' already exists", in.Name))
				return
			}
		}
		lb := &fLB{
			id: uuid.NewString(), name: in.Name, description: in.Description,
			serverID: in.ServerID, lbType: in.LBType, status: "provisioning",
			bindAddress: "192.0.2.10", statsPort: 8404,
		}
		if in.StatsPort != nil {
			lb.statsPort = *in.StatsPort
		}
		poolByName := map[string]*fLBPool{}
		for _, pd := range in.BackendPools {
			p := lbNewPoolDefaults(pd.Name)
			lb.pools = append(lb.pools, p)
			poolByName[p.name] = p
		}
		for _, ld := range in.Listeners {
			pool, ok := poolByName[ld.DefaultPoolName]
			if !ok {
				lbWriteErr(w, http.StatusBadRequest, fmt.Sprintf("Pool '%s' not found", ld.DefaultPoolName))
				return
			}
			poolID := pool.id
			lb.listeners = append(lb.listeners, &fLBListener{
				id: uuid.NewString(), name: ld.Name, port: ld.Port,
				protocol: ld.Protocol, defaultPoolID: &poolID,
			})
		}
		f.lbs[lb.id] = lb
		lbWriteJSON(w, http.StatusCreated, lbRenderLB(lb))
	default:
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (f *lbFake) item(w http.ResponseWriter, r *http.Request, id string) {
	lb, ok := f.lbs[id]
	switch r.Method {
	case http.MethodGet:
		if !ok {
			lbWriteErr(w, http.StatusNotFound, "Load balancer not found")
			return
		}
		// Stand-in for the AWX reconciler: transitional states settle on poll.
		switch lb.status {
		case "provisioning", "updating":
			lb.status = "active"
		case "deleting":
			delete(f.lbs, id)
			lbWriteErr(w, http.StatusNotFound, "Load balancer not found")
			return
		}
		lbWriteJSON(w, http.StatusOK, lbRenderLB(lb))
	case http.MethodPut:
		if !ok {
			lbWriteErr(w, http.StatusBadRequest, "Load balancer not found")
			return
		}
		if lbTransitional[lb.status] {
			lbWriteErr(w, http.StatusBadRequest, "Load balancer is currently "+lb.status)
			return
		}
		var in struct {
			Description *string `json:"description"`
			StatsPort   *int    `json:"stats_port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		if in.Description != nil {
			lb.description = in.Description
		}
		if in.StatsPort != nil {
			lb.statsPort = *in.StatsPort
		}
		lbWriteJSON(w, http.StatusOK, lbRenderLB(lb))
	case http.MethodDelete:
		if !ok {
			lbWriteErr(w, http.StatusBadRequest, "Load balancer not found")
			return
		}
		if lbTransitional[lb.status] {
			lbWriteErr(w, http.StatusBadRequest, "Load balancer is currently "+lb.status)
			return
		}
		lb.status = "deleting"
		w.WriteHeader(http.StatusNoContent)
	default:
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// --- listener endpoints ---------------------------------------------------------

type fLBListenerBody struct {
	Name             *string `json:"name"`
	Port             *int    `json:"port"`
	Protocol         *string `json:"protocol"`
	SSLCert          *string `json:"ssl_cert"`
	SSLKey           *string `json:"ssl_key"`
	SSLCertificateID *string `json:"ssl_certificate_id"`
	DefaultPoolID    *string `json:"default_pool_id"`
	MaxConnections   *int    `json:"max_connections"`
	RateLimitRPS     *int    `json:"rate_limit_rps"`
	RateLimitBurst   *int    `json:"rate_limit_burst"`
}

func (f *lbFake) listenerCreate(w http.ResponseWriter, r *http.Request, lbID string) {
	if r.Method != http.MethodPost {
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	var in fLBListenerBody
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == nil || in.Port == nil || in.Protocol == nil || in.DefaultPoolID == nil {
		lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	for _, existing := range lb.listeners {
		if existing.port == *in.Port {
			lbWriteErr(w, http.StatusBadRequest,
				fmt.Sprintf("Port %d already in use on this load balancer", *in.Port))
			return
		}
	}
	// Fidelity: LBListenerDirectCreate.validate_tls — HTTPS needs a managed
	// cert or an inline pair.
	if *in.Protocol == "HTTPS" && in.SSLCertificateID == nil && (in.SSLCert == nil || in.SSLKey == nil) {
		lbWriteErr(w, http.StatusUnprocessableEntity,
			"HTTPS listeners require either ssl_certificate_id (managed cert) or ssl_cert+ssl_key (inline PEM)")
		return
	}
	l := &fLBListener{
		id: uuid.NewString(), name: *in.Name, port: *in.Port, protocol: *in.Protocol,
		sslCert: in.SSLCert, sslKey: in.SSLKey,
		sslCertID:      in.SSLCertificateID,
		defaultPoolID:  in.DefaultPoolID,
		maxConnections: in.MaxConnections, rateLimitRPS: in.RateLimitRPS, rateLimitBurst: in.RateLimitBurst,
	}
	lb.listeners = append(lb.listeners, l)
	lbWriteJSON(w, http.StatusCreated, lbRenderListener(lb, l))
}

func (f *lbFake) listenerItem(w http.ResponseWriter, r *http.Request, lbID, listenerID string) {
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	var l *fLBListener
	idx := -1
	for i, cand := range lb.listeners {
		if cand.id == listenerID {
			l, idx = cand, i
			break
		}
	}
	if l == nil {
		lbWriteErr(w, http.StatusBadRequest, "Listener not found")
		return
	}
	switch r.Method {
	case http.MethodPut:
		var in fLBListenerBody
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		if in.Name != nil {
			l.name = *in.Name
		}
		if in.SSLCert != nil {
			l.sslCert = in.SSLCert
		}
		if in.SSLKey != nil {
			l.sslKey = in.SSLKey
		}
		if in.SSLCertificateID != nil {
			l.sslCertID = in.SSLCertificateID
		}
		if in.DefaultPoolID != nil {
			l.defaultPoolID = in.DefaultPoolID
		}
		if in.MaxConnections != nil {
			l.maxConnections = in.MaxConnections
		}
		if in.RateLimitRPS != nil {
			l.rateLimitRPS = in.RateLimitRPS
		}
		if in.RateLimitBurst != nil {
			l.rateLimitBurst = in.RateLimitBurst
		}
		lbWriteJSON(w, http.StatusOK, lbRenderListener(lb, l))
	case http.MethodDelete:
		lb.listeners = append(lb.listeners[:idx], lb.listeners[idx+1:]...)
		w.WriteHeader(http.StatusNoContent)
	default:
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// --- pool endpoints -------------------------------------------------------------

type fLBPoolBody struct {
	Name             *string `json:"name"`
	Algorithm        *string `json:"algorithm"`
	HCEnabled        *bool   `json:"health_check_enabled"`
	HCType           *string `json:"health_check_type"`
	HCPath           *string `json:"health_check_path"`
	HCInterval       *int    `json:"health_check_interval"`
	HCTimeout        *int    `json:"health_check_timeout"`
	HCHealthy        *int    `json:"health_check_healthy_threshold"`
	HCUnhealthy      *int    `json:"health_check_unhealthy_threshold"`
	HCExpected       *string `json:"health_check_expected_status"`
	StickyEnabled    *bool   `json:"sticky_enabled"`
	StickyType       *string `json:"sticky_type"`
	StickyCookieName *string `json:"sticky_cookie_name"`
	StickyTTL        *int    `json:"sticky_ttl"`
	ConnectionLimit  *int    `json:"connection_limit"`
}

func lbNewPoolDefaults(name string) *fLBPool {
	return &fLBPool{
		id: uuid.NewString(), name: name, algorithm: "roundrobin",
		hcEnabled: true, hcType: "tcp", hcInterval: 10, hcTimeout: 5,
		hcHealthy: 3, hcUnhealthy: 3, hcExpected: "200",
	}
}

func (f *lbFake) poolCreate(w http.ResponseWriter, r *http.Request, lbID string) {
	if r.Method != http.MethodPost {
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	var in fLBPoolBody
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == nil {
		lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	p := lbNewPoolDefaults(*in.Name)
	lbApplyPoolBody(p, in)
	// Fidelity: inline targets are silently dropped by api.py add_pool.
	lb.pools = append(lb.pools, p)
	lbWriteJSON(w, http.StatusCreated, lbRenderPool(lb, p))
}

func lbApplyPoolBody(p *fLBPool, in fLBPoolBody) {
	if in.Name != nil {
		p.name = *in.Name
	}
	if in.Algorithm != nil {
		p.algorithm = *in.Algorithm
	}
	if in.HCEnabled != nil {
		p.hcEnabled = *in.HCEnabled
	}
	if in.HCType != nil {
		p.hcType = *in.HCType
	}
	if in.HCPath != nil {
		p.hcPath = in.HCPath
	}
	if in.HCInterval != nil {
		p.hcInterval = *in.HCInterval
	}
	if in.HCTimeout != nil {
		p.hcTimeout = *in.HCTimeout
	}
	if in.HCHealthy != nil {
		p.hcHealthy = *in.HCHealthy
	}
	if in.HCUnhealthy != nil {
		p.hcUnhealthy = *in.HCUnhealthy
	}
	if in.HCExpected != nil {
		p.hcExpected = *in.HCExpected
	}
	if in.StickyEnabled != nil {
		p.stickyOn = *in.StickyEnabled
	}
	if in.StickyType != nil {
		p.stickyType = in.StickyType
	}
	if in.StickyCookieName != nil {
		p.stickyName = in.StickyCookieName
	}
	if in.StickyTTL != nil {
		p.stickyTTL = in.StickyTTL
	}
	if in.ConnectionLimit != nil {
		p.connLimit = in.ConnectionLimit
	}
}

func (f *lbFake) poolItem(w http.ResponseWriter, r *http.Request, lbID, poolID string) {
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	var p *fLBPool
	idx := -1
	for i, cand := range lb.pools {
		if cand.id == poolID {
			p, idx = cand, i
			break
		}
	}
	if p == nil {
		lbWriteErr(w, http.StatusBadRequest, "Backend pool not found")
		return
	}
	switch r.Method {
	case http.MethodPut:
		var in fLBPoolBody
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		lbApplyPoolBody(p, in)
		lbWriteJSON(w, http.StatusOK, lbRenderPool(lb, p))
	case http.MethodDelete:
		for _, l := range lb.listeners {
			if l.defaultPoolID != nil && *l.defaultPoolID == poolID {
				lbWriteErr(w, http.StatusBadRequest,
					fmt.Sprintf("Pool is used as default backend by listener '%s'", l.name))
				return
			}
			for _, rule := range l.rules {
				if rule.poolID == poolID {
					lbWriteErr(w, http.StatusBadRequest,
						fmt.Sprintf("Pool is referenced by rule '%s'", rule.name))
					return
				}
			}
		}
		lb.pools = append(lb.pools[:idx], lb.pools[idx+1:]...)
		w.WriteHeader(http.StatusNoContent)
	default:
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// --- target endpoints -----------------------------------------------------------

type fLBTargetBody struct {
	ServerID  *string `json:"server_id"`
	IPAddress *string `json:"ip_address"`
	Port      *int    `json:"port"`
	Weight    *int    `json:"weight"`
	Enabled   *bool   `json:"enabled"`
}

func (f *lbFake) findPool(lb *fLB, poolID string) *fLBPool {
	for _, p := range lb.pools {
		if p.id == poolID {
			return p
		}
	}
	return nil
}

func (f *lbFake) targetCreate(w http.ResponseWriter, r *http.Request, lbID, poolID string) {
	if r.Method != http.MethodPost {
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	p := f.findPool(lb, poolID)
	if p == nil {
		lbWriteErr(w, http.StatusBadRequest, "Backend pool not found")
		return
	}
	var in fLBTargetBody
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Port == nil {
		lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	ip := ""
	if in.IPAddress != nil {
		ip = *in.IPAddress
	}
	if ip == "" && in.ServerID != nil {
		ip = "10.0.0.77" // stands in for server ipv4/nebula_ip resolution
	}
	if ip == "" {
		lbWriteErr(w, http.StatusBadRequest, "ip_address is required")
		return
	}
	weight := 100
	if in.Weight != nil {
		weight = *in.Weight
	}
	t := &fLBTarget{
		id: uuid.NewString(), serverID: in.ServerID, ip: ip, port: *in.Port,
		weight: weight, enabled: true,
	}
	p.targets = append(p.targets, t)
	lbWriteJSON(w, http.StatusCreated, lbRenderTarget(p, t))
}

func (f *lbFake) targetItem(w http.ResponseWriter, r *http.Request, lbID, poolID, targetID string) {
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	p := f.findPool(lb, poolID)
	if p == nil {
		lbWriteErr(w, http.StatusBadRequest, "Backend pool not found")
		return
	}
	var t *fLBTarget
	idx := -1
	for i, cand := range p.targets {
		if cand.id == targetID {
			t, idx = cand, i
			break
		}
	}
	if t == nil {
		lbWriteErr(w, http.StatusBadRequest, "Target not found")
		return
	}
	switch r.Method {
	case http.MethodPut:
		var in fLBTargetBody
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		if in.ServerID != nil {
			t.serverID = in.ServerID
		}
		if in.IPAddress != nil {
			t.ip = *in.IPAddress
		}
		if in.Port != nil {
			t.port = *in.Port
		}
		if in.Weight != nil {
			t.weight = *in.Weight
		}
		if in.Enabled != nil {
			t.enabled = *in.Enabled
		}
		lbWriteJSON(w, http.StatusOK, lbRenderTarget(p, t))
	case http.MethodDelete:
		p.targets = append(p.targets[:idx], p.targets[idx+1:]...)
		w.WriteHeader(http.StatusNoContent)
	default:
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// --- rule endpoints -------------------------------------------------------------

type fLBRuleBody struct {
	Name           *string `json:"name"`
	Priority       *int    `json:"priority"`
	ConditionType  *string `json:"condition_type"`
	ConditionValue *string `json:"condition_value"`
	TargetPoolID   *string `json:"target_pool_id"`
}

const lbPriorityConflictDetail = `duplicate key value violates unique constraint "uq_lb_rules_listener_priority"`

func (f *lbFake) findListener(lb *fLB, listenerID string) *fLBListener {
	for _, l := range lb.listeners {
		if l.id == listenerID {
			return l
		}
	}
	return nil
}

func (f *lbFake) ruleCreate(w http.ResponseWriter, r *http.Request, lbID, listenerID string) {
	if r.Method != http.MethodPost {
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	l := f.findListener(lb, listenerID)
	if l == nil {
		lbWriteErr(w, http.StatusBadRequest, "Listener not found")
		return
	}
	var in fLBRuleBody
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil ||
		in.Name == nil || in.Priority == nil || in.ConditionType == nil ||
		in.ConditionValue == nil || in.TargetPoolID == nil {
		lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	if f.findPool(lb, *in.TargetPoolID) == nil {
		lbWriteErr(w, http.StatusBadRequest, "Target pool not found on this load balancer")
		return
	}
	for _, existing := range l.rules {
		if existing.priority == *in.Priority {
			// Fidelity: the backend has no clean handler for this — the DB
			// unique constraint escapes as an unhandled 500.
			lbWriteErr(w, http.StatusInternalServerError, lbPriorityConflictDetail)
			return
		}
	}
	rule := &fLBRule{
		id: uuid.NewString(), name: *in.Name, priority: *in.Priority,
		condType: *in.ConditionType, condValue: *in.ConditionValue, poolID: *in.TargetPoolID,
	}
	l.rules = append(l.rules, rule)
	lbWriteJSON(w, http.StatusCreated, lbRenderRule(l, rule))
}

func (f *lbFake) ruleItem(w http.ResponseWriter, r *http.Request, lbID, listenerID, ruleID string) {
	lb := f.lbGuard(w, lbID)
	if lb == nil {
		return
	}
	l := f.findListener(lb, listenerID)
	if l == nil {
		lbWriteErr(w, http.StatusBadRequest, "Listener not found")
		return
	}
	var rule *fLBRule
	idx := -1
	for i, cand := range l.rules {
		if cand.id == ruleID {
			rule, idx = cand, i
			break
		}
	}
	if rule == nil {
		lbWriteErr(w, http.StatusBadRequest, "Rule not found")
		return
	}
	switch r.Method {
	case http.MethodPut:
		var in fLBRuleBody
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			lbWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		if in.Priority != nil {
			for _, other := range l.rules {
				if other.id != rule.id && other.priority == *in.Priority {
					lbWriteErr(w, http.StatusInternalServerError, lbPriorityConflictDetail)
					return
				}
			}
			rule.priority = *in.Priority
		}
		if in.Name != nil {
			rule.name = *in.Name
		}
		if in.ConditionType != nil {
			rule.condType = *in.ConditionType
		}
		if in.ConditionValue != nil {
			rule.condValue = *in.ConditionValue
		}
		if in.TargetPoolID != nil {
			rule.poolID = *in.TargetPoolID
		}
		lbWriteJSON(w, http.StatusOK, lbRenderRule(l, rule))
	case http.MethodDelete:
		l.rules = append(l.rules[:idx], l.rules[idx+1:]...)
		w.WriteHeader(http.StatusNoContent)
	default:
		lbWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// --- rendering ------------------------------------------------------------------

const lbFakeTS = "2026-01-01T00:00:00Z"

func lbRenderLB(lb *fLB) map[string]any {
	listeners := []any{}
	for _, l := range lb.listeners {
		listeners = append(listeners, lbRenderListener(lb, l))
	}
	pools := []any{}
	total := 0
	for _, p := range lb.pools {
		pools = append(pools, lbRenderPool(lb, p))
		total += len(p.targets)
	}
	return map[string]any{
		"id": lb.id, "tenant_id": "test-tenant", "name": lb.name,
		"description": lb.description, "server_id": lb.serverID,
		"lb_type": lb.lbType, "status": lb.status, "status_message": lb.statusMessage,
		"bind_address": lb.bindAddress, "stats_port": lb.statsPort,
		"listeners": listeners, "backend_pools": pools,
		"listener_count": len(lb.listeners), "pool_count": len(lb.pools),
		"total_targets": total, "created_at": lbFakeTS, "updated_at": lbFakeTS,
	}
}

func lbRenderListener(lb *fLB, l *fLBListener) map[string]any {
	rules := []any{}
	for _, rule := range l.rules {
		rules = append(rules, lbRenderRule(l, rule))
	}
	return map[string]any{
		"id": l.id, "lb_id": lb.id, "name": l.name, "port": l.port,
		"protocol": l.protocol, "ssl_certificate_id": l.sslCertID,
		"default_pool_id": l.defaultPoolID, "max_connections": l.maxConnections,
		"rate_limit_rps": l.rateLimitRPS, "rate_limit_burst": l.rateLimitBurst,
		"rules": rules, "rule_count": len(l.rules), "has_tls": l.protocol == "HTTPS",
		"created_at": lbFakeTS, "updated_at": lbFakeTS,
	}
}

func lbRenderPool(lb *fLB, p *fLBPool) map[string]any {
	targets := []any{}
	healthy := 0
	for _, t := range p.targets {
		targets = append(targets, lbRenderTarget(p, t))
		if t.enabled {
			healthy++
		}
	}
	return map[string]any{
		"id": p.id, "lb_id": lb.id, "name": p.name, "algorithm": p.algorithm,
		"health_check_enabled": p.hcEnabled, "health_check_type": p.hcType,
		"health_check_path": p.hcPath, "health_check_interval": p.hcInterval,
		"health_check_timeout": p.hcTimeout, "health_check_healthy_threshold": p.hcHealthy,
		"health_check_unhealthy_threshold": p.hcUnhealthy,
		"health_check_expected_status":     p.hcExpected,
		"sticky_enabled":                   p.stickyOn, "sticky_type": p.stickyType,
		"sticky_cookie_name": p.stickyName, "sticky_ttl": p.stickyTTL,
		"connection_limit": p.connLimit, "targets": targets,
		"target_count": len(p.targets), "healthy_targets": healthy,
		"created_at": lbFakeTS, "updated_at": lbFakeTS,
	}
}

func lbRenderTarget(p *fLBPool, t *fLBTarget) map[string]any {
	return map[string]any{
		"id": t.id, "pool_id": p.id, "server_id": t.serverID, "ip_address": t.ip,
		"port": t.port, "weight": t.weight, "enabled": t.enabled,
		"created_at": lbFakeTS, "updated_at": lbFakeTS,
	}
}

func lbRenderRule(l *fLBListener, rule *fLBRule) map[string]any {
	return map[string]any{
		"id": rule.id, "listener_id": l.id, "name": rule.name, "priority": rule.priority,
		"condition_type": rule.condType, "condition_value": rule.condValue,
		"target_pool_id": rule.poolID, "created_at": lbFakeTS, "updated_at": lbFakeTS,
	}
}

func lbWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func lbWriteErr(w http.ResponseWriter, code int, detail string) {
	lbWriteJSON(w, code, map[string]string{"detail": detail})
}
