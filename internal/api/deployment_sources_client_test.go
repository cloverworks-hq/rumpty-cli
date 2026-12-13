package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestClient_CreateDeploymentSource_newUpload(t *testing.T) {
	t.Parallel()

	var body map[string]any
	var workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST /v1/deployments/sources", r.Method+" "+r.URL.Path)
		workspace = r.Header.Get("X-Workspace-Slug")
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeJSON(t, w, http.StatusCreated, apiEnvelope(true, "ok", "", json.RawMessage(`{
			"source": {"uid": "src-1", "status": "pending", "sha256": "ab", "size_bytes": 10},
			"upload": {"url": "https://storage.example/put", "method": "PUT", "headers": {"x-amz-checksum-sha256": "q83v"}, "expires_at": "2026-12-13T10:00:00Z"}
		}`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").CreateDeploymentSource(context.Background(), "acme", &api.CreateDeploymentSourceRequest{
		SHA256: "ab", SizeBytes: 10, Deployment: "dep-1", Git: &api.DeploymentSourceGit{Branch: "main", Commit: "abc123", Dirty: true},
	})
	require.NoError(t, err)
	assert.Equal(t, "acme", workspace)
	assert.Equal(t, map[string]any{"sha256": "ab", "size_bytes": float64(10), "deployment": "dep-1", "git": map[string]any{"branch": "main", "commit": "abc123", "dirty": true}}, body)
	assert.Equal(t, "src-1", got.Source.UID)
	require.NotNil(t, got.Upload)
	assert.Equal(t, "q83v", got.Upload.Headers["x-amz-checksum-sha256"])
}

func TestClient_CreateDeploymentSource_alreadyUploaded(t *testing.T) {
	t.Parallel()

	var body map[string]any
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "source already uploaded", "", json.RawMessage(`{
			"source": {"uid": "src-1", "status": "ready", "sha256": "ab", "size_bytes": 10, "deployment_uid": "dep-1"},
			"upload": null
		}`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").CreateDeploymentSource(context.Background(), "acme", &api.CreateDeploymentSourceRequest{SHA256: "ab", SizeBytes: 10})
	require.NoError(t, err)
	assert.Nil(t, got.Upload)
	assert.Equal(t, "ready", got.Source.Status)
	assert.NotContains(t, body, "deployment")
	assert.NotContains(t, body, "git")
}

func TestClient_CreateDeploymentSource_retriesWhileStorageIsProvisioned(t *testing.T) {
	defer api.SetSourceProvisioningDelays([]time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})()

	var calls atomic.Int32
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			writeJSON(t, w, http.StatusConflict, apiEnvelope(false, "source storage is being set up", "source_storage_provisioning", nil))
			return
		}
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(`{"source":{"uid":"src-1","status":"ready"},"upload":null}`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").CreateDeploymentSource(context.Background(), "acme", &api.CreateDeploymentSourceRequest{SHA256: "ab", SizeBytes: 1})
	require.NoError(t, err)
	assert.Equal(t, int32(3), calls.Load())
	assert.Equal(t, "src-1", got.Source.UID)
}

func TestClient_CreateDeploymentSource_givesUpAfterTheRetries(t *testing.T) {
	defer api.SetSourceProvisioningDelays([]time.Duration{time.Millisecond, time.Millisecond})()

	var calls atomic.Int32
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(t, w, http.StatusConflict, apiEnvelope(false, "source storage is being set up for this workspace; retry in a few seconds", "source_storage_provisioning", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").CreateDeploymentSource(context.Background(), "acme", &api.CreateDeploymentSourceRequest{SHA256: "ab", SizeBytes: 1})
	require.ErrorContains(t, err, "source storage is being set up")
	assert.Equal(t, int32(3), calls.Load())
}

func TestClient_CreateDeploymentSource_otherConflictsAreNotRetried(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(t, w, http.StatusConflict, apiEnvelope(false, "a bucket with that name exists", "", nil))
	}))

	_, err := api.NewClient(srv.URL, "tok").CreateDeploymentSource(context.Background(), "acme", &api.CreateDeploymentSourceRequest{SHA256: "ab", SizeBytes: 1})
	require.ErrorContains(t, err, "a bucket with that name exists")
	assert.Equal(t, int32(1), calls.Load())
}

func TestClient_UploadDeploymentSource_sendsExactlyTheReturnedHeaders(t *testing.T) {
	t.Parallel()

	var got *http.Request
	var body string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		w.WriteHeader(http.StatusOK)
	}))

	upload := &api.SourceUpload{URL: srv.URL + "/bucket/key?X-Amz-Signature=sig", Method: "PUT", Headers: map[string]string{"x-amz-checksum-sha256": "q83v", "Content-Type": "application/gzip"}}
	err := api.NewClient("https://api.example", "tok").UploadDeploymentSource(context.Background(), upload, strings.NewReader("archive"), 7)
	require.NoError(t, err)
	assert.Equal(t, http.MethodPut, got.Method)
	assert.Equal(t, "/bucket/key", got.URL.Path)
	assert.Equal(t, "q83v", got.Header.Get("x-amz-checksum-sha256"))
	assert.Equal(t, "application/gzip", got.Header.Get("Content-Type"))
	assert.Empty(t, got.Header.Get("Authorization"), "the API key never goes to storage")
	assert.Empty(t, got.Header.Get("X-Workspace-Slug"))
	assert.Equal(t, int64(7), got.ContentLength)
	assert.Equal(t, "archive", body)
}

func TestClient_UploadDeploymentSource_errorHidesTheURL(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<Error><Code>SignatureDoesNotMatch</Code></Error>")
	}))

	upload := &api.SourceUpload{URL: srv.URL + "/k?X-Amz-Signature=topsecret", Method: "PUT"}
	err := api.NewClient("https://api.example", "tok").UploadDeploymentSource(context.Background(), upload, strings.NewReader("x"), 1)
	require.ErrorContains(t, err, "403 Forbidden")
	assert.NotContains(t, err.Error(), "topsecret")

	upload.URL = "http://127.0.0.1:1/k?X-Amz-Signature=topsecret"
	err = api.NewClient("https://api.example", "tok").UploadDeploymentSource(context.Background(), upload, strings.NewReader("x"), 1)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "topsecret")
}

func TestClient_CompleteDeploymentSource(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST /v1/deployments/sources/src-1/complete", r.Method+" "+r.URL.Path)
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "source ready", "", json.RawMessage(`{"uid":"src-1","status":"ready"}`)))
	}))
	got, err := api.NewClient(srv.URL, "tok").CompleteDeploymentSource(context.Background(), "acme", "src-1")
	require.NoError(t, err)
	assert.Equal(t, "ready", got.Status)
}

func TestClient_CompleteDeploymentSource_mismatch(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusConflict, apiEnvelope(false, "the uploaded archive does not match sha256; register and upload it again", "", nil))
	}))
	_, err := api.NewClient(srv.URL, "tok").CompleteDeploymentSource(context.Background(), "acme", "src-1")
	require.EqualError(t, err, "the uploaded archive was rejected (the uploaded archive does not match sha256; register and upload it again); run the deploy again")
}

func TestClient_CreateDeployment_sendsTheSource(t *testing.T) {
	t.Parallel()

	var body map[string]any
	var idempotency string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST /v1/deployments", r.Method+" "+r.URL.Path)
		idempotency = r.Header.Get("X-Idempotency")
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "ok", "", json.RawMessage(`{"operation_id":"op-1","status":"queued","deployment":{"uid":"dep-1","slug":"my-app"},"run":{"uid":"run-1","status":"queued"}}`)))
	}))
	got, err := api.NewClient(srv.URL, "tok").CreateDeployment(context.Background(), "acme", &api.CreateDeploymentRequest{Name: "my-app", PlanSlug: "deploy-free", SourceUID: "src-1", Port: 3000, DeployNow: true}, "key-1")
	require.NoError(t, err)
	assert.Equal(t, "key-1", idempotency)
	assert.Equal(t, map[string]any{"name": "my-app", "plan_slug": "deploy-free", "source_uid": "src-1", "port": float64(3000), "deploy_now": true}, body)
	require.NotNil(t, got.Deployment)
	assert.Equal(t, "my-app", got.Deployment.Slug)
	assert.Equal(t, "run-1", got.Run.UID)
}

func TestClient_DeploySource(t *testing.T) {
	t.Parallel()

	var body map[string]any
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST /v1/deployments/dep-1/deploy", r.Method+" "+r.URL.Path)
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		writeJSON(t, w, http.StatusAccepted, apiEnvelope(true, "ok", "", json.RawMessage(`{"operation_id":"op-1","run":{"uid":"run-2"}}`)))
	}))
	got, err := api.NewClient(srv.URL, "tok").DeploySource(context.Background(), "acme", "dep-1", api.DeploySourceRequest{SourceUID: "src-1", CommitMessage: "fix"}, "k")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"source_uid": "src-1", "commit_message": "fix"}, body)
	assert.Equal(t, "run-2", got.Run.UID)
}

func TestClient_ListDeploymentPlans(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET /v1/deployments/plans", r.Method+" "+r.URL.Path)
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(`[{"slug":"deploy-free","name":"Free","cpu_limit_millis":250,"memory_mib":512,"monthly_price_cents":0,"currency":"USD","free_allowance_count":1,"available":true}]`)))
	}))
	got, err := api.NewClient(srv.URL, "tok").ListDeploymentPlans(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 250, got[0].CPULimitMillis)
	assert.Equal(t, 1, got[0].FreeAllowanceCount)
}

func TestClient_UploadDeploymentSource_refusesPlainHTTP(t *testing.T) {
	t.Parallel()

	upload := &api.SourceUpload{URL: "http://storage.example/k?X-Amz-Signature=topsecret", Method: "PUT"}
	err := api.NewClient("https://api.example", "tok").UploadDeploymentSource(context.Background(), upload, strings.NewReader("x"), 1)
	require.ErrorContains(t, err, "not https")
	assert.NotContains(t, err.Error(), "topsecret")
}

func TestClient_GetDeploymentSourceDownload(t *testing.T) {
	t.Parallel()

	var workspace string
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET /v1/deployments/sources/src-1/download", r.Method+" "+r.URL.Path)
		workspace = r.Header.Get("X-Workspace-Slug")
		writeJSON(t, w, http.StatusOK, apiEnvelope(true, "ok", "", json.RawMessage(`{
			"url": "https://storage.example/get", "expires_at": "2026-12-13T10:10:00Z", "size_bytes": 42, "sha256": "ab", "format": "tar.gz"
		}`)))
	}))

	got, err := api.NewClient(srv.URL, "tok").GetDeploymentSourceDownload(context.Background(), "acme", "src-1")
	require.NoError(t, err)
	assert.Equal(t, "acme", workspace)
	assert.Equal(t, api.SourceDownload{URL: "https://storage.example/get", ExpiresAt: "2026-12-13T10:10:00Z", SizeBytes: 42, SHA256: "ab", Format: "tar.gz"}, got)
}

func TestClient_DownloadDeploymentSource(t *testing.T) {
	t.Parallel()

	var got *http.Request
	srv := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		if strings.Contains(r.URL.RawQuery, "expired") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "archive")
	}))
	client := api.NewClient("https://api.example", "tok")

	body, err := client.DownloadDeploymentSource(context.Background(), &api.SourceDownload{URL: srv.URL + "/k?X-Amz-Signature=sig"})
	require.NoError(t, err)
	data, err := io.ReadAll(body)
	require.NoError(t, err)
	require.NoError(t, body.Close())
	assert.Equal(t, "archive", string(data))
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Empty(t, got.Header.Get("Authorization"), "the API key never goes to storage")

	_, err = client.DownloadDeploymentSource(context.Background(), &api.SourceDownload{URL: srv.URL + "/k?expired=1&X-Amz-Signature=topsecret"})
	require.ErrorContains(t, err, "403 Forbidden")
	assert.NotContains(t, err.Error(), "topsecret")

	_, err = client.DownloadDeploymentSource(context.Background(), &api.SourceDownload{URL: "http://storage.example/k"})
	require.ErrorContains(t, err, "not https")
}
