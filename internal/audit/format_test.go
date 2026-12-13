package audit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/audit"
)

func TestDetails(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		entry api.AuditLogEntry
		want  string
	}{
		"no metadata":       {api.AuditLogEntry{Description: "Successfully created web-1"}, "—"},
		"only unknown keys": {api.AuditLogEntry{Metadata: map[string]any{"operation_id": "op-1", "uid": "vm-1"}}, "—"},
		"vm in fixed order": {api.AuditLogEntry{Metadata: map[string]any{
			"zone": "lagos-1", "plan": "s-2vcpu-4gb", "image": "ubuntu-24.04", "size_gib": float64(80),
		}}, "ubuntu-24.04 · s-2vcpu-4gb · 80 GiB · lagos-1"},
		"engine and version": {api.AuditLogEntry{Metadata: map[string]any{"engine": "postgres", "version": "16"}}, "postgres 16"},
		"version alone":      {api.AuditLogEntry{Metadata: map[string]any{"version": "16"}}, "16"},
		"size as text":       {api.AuditLogEntry{Metadata: map[string]any{"size_gib": "20"}}, "20 GiB"},
		"nested value":       {api.AuditLogEntry{Metadata: map[string]any{"zone": map[string]any{"id": "z1"}}}, `{"id":"z1"}`},
		"blank values":       {api.AuditLogEntry{Metadata: map[string]any{"plan": "  ", "zone": nil}}, "—"},
		"reason on failure": {api.AuditLogEntry{Action: "vm.create.failed", Status: "failed",
			Metadata: map[string]any{"reason": "quota exceeded", "plan": "s-1"}}, "quota exceeded · s-1"},
		"reason ignored on success": {api.AuditLogEntry{Action: "vm.create.success", Status: "successful",
			Metadata: map[string]any{"reason": "stale", "plan": "s-1"}}, "s-1"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, audit.Details(&tc.entry))
		})
	}
}

func TestVia(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		entry api.AuditLogEntry
		want  string
	}{
		"cli":           {api.AuditLogEntry{ActorType: "session", UserAgent: "rumpty-cli/1.0.0 (darwin; arm64)"}, "cli"},
		"console":       {api.AuditLogEntry{ActorType: "session", UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X)"}, "console"},
		"api key":       {api.AuditLogEntry{ActorType: "api_key", UserAgent: "rumpty-cli/1.0.0"}, "api key"},
		"system actor":  {api.AuditLogEntry{Actor: "system"}, "system"},
		"system type":   {api.AuditLogEntry{ActorType: "system", Actor: "scheduler"}, "system"},
		"other client":  {api.AuditLogEntry{ActorType: "session", UserAgent: "curl/8.4.0"}, "api"},
		"no user agent": {api.AuditLogEntry{ActorType: "session"}, "api"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, audit.Via(&tc.entry))
		})
	}
}

func TestOutcome(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		entry api.AuditLogEntry
		want  string
	}{
		"requested action":         {api.AuditLogEntry{Action: "vm.create.requested", Status: "successful"}, "requested"},
		"request on older servers": {api.AuditLogEntry{Action: "vm.create.success", Status: "successful", Description: "Requested to create web-1"}, "requested"},
		"result":                   {api.AuditLogEntry{Action: "vm.create.success", Status: "successful", Description: "Successfully created web-1"}, "succeeded"},
		"failed":                   {api.AuditLogEntry{Action: "vm.create.failed", Status: "failed", Description: "Requested to create web-1"}, "failed"},
		"other status":             {api.AuditLogEntry{Action: "vm.resize", Status: "pending"}, "pending"},
		"no status":                {api.AuditLogEntry{Action: "vm.resize"}, ""},
		"requested in plain text":  {api.AuditLogEntry{Action: "user.password_reset", Status: "successful", Description: "Requested password reset"}, "succeeded"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, audit.Outcome(&tc.entry))
		})
	}
}
