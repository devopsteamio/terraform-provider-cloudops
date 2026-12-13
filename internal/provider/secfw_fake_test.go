package provider

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// secfwPathParts splits a request path into segments. The fake dispatches
// custom handlers via ServeMux.Handler (not ServeHTTP), so r.PathValue is
// never populated — ids must be parsed from the URL directly.
func secfwPathParts(r *http.Request) []string {
	return strings.Split(strings.Trim(r.URL.Path, "/"), "/")
}

// secfwFake extends the generic fake with the security & firewall family's
// nested sub-resources (SG rules, SG memberships, policy rules, server
// firewall state), which the generic collection CRUD cannot model.
type secfwFake struct {
	*fake.Server
	mu          sync.Mutex
	sgRules     map[string]map[string]fake.Item // sgID -> ruleID -> rule
	policyRules map[string]map[string]fake.Item // policyID -> ruleID -> rule
	sgMembers   map[string]map[string]bool      // serverID -> sgID -> member
	fwPolicies  map[string]map[string]bool      // serverID -> policyID -> assigned (nil map = no record)
}

func newSecfwFake() *secfwFake {
	f := &secfwFake{
		Server:      fake.New(),
		sgRules:     map[string]map[string]fake.Item{},
		policyRules: map[string]map[string]fake.Item{},
		sgMembers:   map[string]map[string]bool{},
		fwPolicies:  map[string]map[string]bool{},
	}

	f.Register(fake.Collection{
		Path: "/api/security-groups",
		OnCreate: func(item fake.Item) {
			if _, ok := item["group_type"]; !ok {
				item["group_type"] = "baremetal"
			}
			item["vlan_id"] = 101
			item["is_default"] = false
		},
	})
	f.Register(fake.Collection{
		Path:         "/api/networks",
		ListEnvelope: "networks",
		OnCreate: func(item fake.Item) {
			if _, ok := item["bridge_name"]; !ok {
				item["bridge_name"] = "virbr0"
			}
			if _, ok := item["network_type"]; !ok {
				item["network_type"] = "bridge"
			}
			item["available_ips"] = 250
			item["used_ips"] = 1
		},
	})
	f.Register(fake.Collection{
		Path: "/api/firewall/policies",
		OnCreate: func(item fake.Item) {
			item["is_system"] = false
			item["rules"] = []any{}
		},
	})

	// Security group rules. Parent id is path segment 2 ("api/security-groups/<id>/...").
	f.Handle("/api/security-groups/{sg_id}/rules", f.handleRuleCollection(
		"/api/security-groups", 2, "security_group_id", f.sgRules))
	f.Handle("/api/security-groups/{sg_id}/rules/{rule_id}", f.handleRuleItem(
		"/api/security-groups", 2, 4, f.sgRules))

	// Security group <-> server memberships.
	f.Handle("/api/security-groups/{sg_id}/servers", f.handleSGServers)
	f.Handle("/api/security-groups/{sg_id}/servers/{server_id}", f.handleSGServerItem)

	// Firewall policy rules. Parent id is segment 3 ("api/firewall/policies/<id>/...").
	f.Handle("/api/firewall/policies/{policy_id}/rules", f.handleRuleCollection(
		"/api/firewall/policies", 3, "policy_id", f.policyRules))
	f.Handle("/api/firewall/policies/{policy_id}/rules/{rule_id}", f.handleRuleItem(
		"/api/firewall/policies", 3, 5, f.policyRules))

	// Server firewall state + policy attachments.
	f.Handle("/api/firewall/servers/{server_id}", f.handleServerFirewall)
	f.Handle("/api/firewall/servers/{server_id}/assign", f.handleAssignPolicy)
	f.Handle("/api/firewall/servers/{server_id}/policies/{policy_id}", f.handleUnassignPolicy)

	return f
}

func secfwWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func secfwWriteErr(w http.ResponseWriter, code int, detail string) {
	secfwWriteJSON(w, code, map[string]string{"detail": detail})
}

func secfwFillRuleDefaults(in fake.Item) {
	if _, ok := in["source"]; !ok {
		in["source"] = "0.0.0.0/0"
	}
	if _, ok := in["destination"]; !ok {
		in["destination"] = "0.0.0.0/0"
	}
	if _, ok := in["action"]; !ok {
		in["action"] = "allow"
	}
	if _, ok := in["position"]; !ok {
		in["position"] = 0
	}
}

// handleRuleCollection serves GET (list) and POST (create) for nested rules
// under either parent collection.
func (f *secfwFake) handleRuleCollection(parentColl string, parentIdx int, parentField string, store map[string]map[string]fake.Item) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parentID := secfwPathParts(r)[parentIdx]
		if f.Get(parentColl, parentID) == nil {
			secfwWriteErr(w, http.StatusNotFound, "Not found")
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			rules := []fake.Item{}
			for _, rule := range store[parentID] {
				rules = append(rules, rule)
			}
			secfwWriteJSON(w, http.StatusOK, rules)
		case http.MethodPost:
			var in fake.Item
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				secfwWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
				return
			}
			secfwFillRuleDefaults(in)
			id := uuid.NewString()
			in["id"] = id
			in[parentField] = parentID
			in["created_at"] = "2026-01-01T00:00:00Z"
			in["updated_at"] = "2026-01-01T00:00:00Z"
			if store[parentID] == nil {
				store[parentID] = map[string]fake.Item{}
			}
			store[parentID][id] = in
			secfwWriteJSON(w, http.StatusCreated, in)
		default:
			secfwWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	}
}

// handleRuleItem serves PUT and DELETE for one nested rule.
func (f *secfwFake) handleRuleItem(parentColl string, parentIdx, ruleIdx int, store map[string]map[string]fake.Item) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts := secfwPathParts(r)
		parentID, ruleID := parts[parentIdx], parts[ruleIdx]
		if f.Get(parentColl, parentID) == nil {
			secfwWriteErr(w, http.StatusNotFound, "Not found")
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		rule, ok := store[parentID][ruleID]
		if !ok {
			secfwWriteErr(w, http.StatusNotFound, "Firewall rule not found")
			return
		}
		switch r.Method {
		case http.MethodPut:
			var in fake.Item
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				secfwWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
				return
			}
			// Backend applies every non-null field, including "".
			for k, v := range in {
				if v == nil {
					continue
				}
				rule[k] = v
			}
			rule["updated_at"] = "2026-01-02T00:00:00Z"
			secfwWriteJSON(w, http.StatusOK, rule)
		case http.MethodDelete:
			delete(store[parentID], ruleID)
			secfwWriteJSON(w, http.StatusOK, map[string]string{"message": "Firewall rule deleted successfully"})
		default:
			secfwWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	}
}

// handleSGServers serves GET /api/security-groups/{sg_id}/servers.
func (f *secfwFake) handleSGServers(w http.ResponseWriter, r *http.Request) {
	sgID := secfwPathParts(r)[2]
	if f.Get("/api/security-groups", sgID) == nil {
		secfwWriteErr(w, http.StatusNotFound, "Security group not found")
		return
	}
	if r.Method != http.MethodGet {
		secfwWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	servers := []fake.Item{}
	for serverID, groups := range f.sgMembers {
		if groups[sgID] {
			servers = append(servers, fake.Item{
				"id":          serverID,
				"name":        "srv-" + serverID[:8],
				"nebula_ip":   nil,
				"status":      "active",
				"server_type": "baremetal",
			})
		}
	}
	secfwWriteJSON(w, http.StatusOK, map[string]any{"servers": servers})
}

// handleSGServerItem serves POST (assign) and DELETE (remove) for one membership.
// Mirrors the backend guards: duplicate assign = 400, removing the last group = 400.
// Every server is implicitly seeded into the tenant default group on first
// contact, like the real platform does at provision time.
func (f *secfwFake) handleSGServerItem(w http.ResponseWriter, r *http.Request) {
	parts := secfwPathParts(r)
	sgID, serverID := parts[2], parts[4]
	if f.Get("/api/security-groups", sgID) == nil {
		secfwWriteErr(w, http.StatusNotFound, "Security group not found")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method {
	case http.MethodPost:
		if f.sgMembers[serverID] == nil {
			f.sgMembers[serverID] = map[string]bool{"__default__": true}
		}
		if f.sgMembers[serverID][sgID] {
			secfwWriteErr(w, http.StatusBadRequest, "Server already assigned to this security group")
			return
		}
		f.sgMembers[serverID][sgID] = true
		secfwWriteJSON(w, http.StatusCreated, map[string]string{"message": "Server assigned to security group"})
	case http.MethodDelete:
		if !f.sgMembers[serverID][sgID] {
			secfwWriteErr(w, http.StatusBadRequest, "Server is not assigned to this security group")
			return
		}
		if len(f.sgMembers[serverID]) <= 1 {
			secfwWriteErr(w, http.StatusBadRequest,
				"A server must remain in at least one security group — assign it to another group before removing this one")
			return
		}
		delete(f.sgMembers[serverID], sgID)
		secfwWriteJSON(w, http.StatusOK, map[string]string{"message": "Server removed from security group"})
	default:
		secfwWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// serverFirewallJSON renders a ServerFirewallResponse. Callers hold f.mu.
func (f *secfwFake) serverFirewallJSON(serverID string) fake.Item {
	policies := []fake.Item{}
	for pid := range f.fwPolicies[serverID] {
		p := f.Get("/api/firewall/policies", pid)
		if p == nil {
			continue
		}
		policies = append(policies, fake.Item{
			"id":          pid,
			"name":        p["name"],
			"description": p["description"],
			"is_system":   p["is_system"],
			"tenant_id":   p["tenant_id"],
			"created_at":  p["created_at"],
			"updated_at":  p["updated_at"],
		})
	}
	status := "unmanaged"
	if len(policies) > 0 {
		status = "managed"
	}
	return fake.Item{
		"id":                "fw-" + serverID,
		"server_id":         serverID,
		"status":            status,
		"detected_backend":  nil,
		"detected_rules":    nil,
		"user_consent":      true,
		"last_applied_at":   nil,
		"last_detection_at": nil,
		"created_at":        "2026-01-01T00:00:00Z",
		"updated_at":        "2026-01-01T00:00:00Z",
		"policies":          policies,
	}
}

// handleServerFirewall serves GET /api/firewall/servers/{server_id}; like the
// backend it returns JSON null (not 404) when the server has no record.
func (f *secfwFake) handleServerFirewall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		secfwWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	serverID := secfwPathParts(r)[3]
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fwPolicies[serverID] == nil {
		secfwWriteJSON(w, http.StatusOK, nil)
		return
	}
	secfwWriteJSON(w, http.StatusOK, f.serverFirewallJSON(serverID))
}

// handleAssignPolicy serves POST /api/firewall/servers/{server_id}/assign
// (idempotent, like the backend).
func (f *secfwFake) handleAssignPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		secfwWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	serverID := secfwPathParts(r)[3]
	var in struct {
		PolicyID string `json:"policy_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.PolicyID == "" {
		secfwWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	if f.Get("/api/firewall/policies", in.PolicyID) == nil {
		secfwWriteErr(w, http.StatusBadRequest, "Policy not found")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fwPolicies[serverID] == nil {
		f.fwPolicies[serverID] = map[string]bool{}
	}
	f.fwPolicies[serverID][in.PolicyID] = true
	secfwWriteJSON(w, http.StatusOK, f.serverFirewallJSON(serverID))
}

// handleUnassignPolicy serves DELETE /api/firewall/servers/{server_id}/policies/{policy_id}
// (unassigning an absent link is silently OK, like the backend).
func (f *secfwFake) handleUnassignPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		secfwWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	parts := secfwPathParts(r)
	serverID, policyID := parts[3], parts[5]
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fwPolicies[serverID] != nil {
		delete(f.fwPolicies[serverID], policyID)
	}
	secfwWriteJSON(w, http.StatusOK, f.serverFirewallJSON(serverID))
}

// sgRuleCount reports how many rules a security group holds (test assertions).
func (f *secfwFake) sgRuleCount(sgID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sgRules[sgID])
}

// policyRuleCount reports how many rules a policy holds (test assertions).
func (f *secfwFake) policyRuleCount(policyID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.policyRules[policyID])
}

// serverPolicyCount reports how many policies are assigned to a server.
func (f *secfwFake) serverPolicyCount(serverID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.fwPolicies[serverID])
}

// serverMemberOf reports whether a server is in a security group.
func (f *secfwFake) serverMemberOf(serverID, sgID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sgMembers[serverID][sgID]
}

// serverNonDefaultSGCount counts a server's memberships excluding the
// implicit tenant default group.
func (f *secfwFake) serverNonDefaultSGCount(serverID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for sg := range f.sgMembers[serverID] {
		if sg != "__default__" {
			n++
		}
	}
	return n
}
