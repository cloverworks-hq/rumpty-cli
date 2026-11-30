package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxEventSize caps one server-sent event; a longer one is skipped.
const maxEventSize = 1 << 20

type streamEvent struct {
	Name string
	Data []byte
}

// streamEvents reads a text/event-stream response and calls onEvent for each
// event until the server closes the stream, ctx ends or onEvent fails.
func (c *Client) streamEvents(ctx context.Context, path, workspace string, query url.Values, onEvent func(streamEvent) error) error {
	if c.err != nil {
		return c.err
	}
	u := strings.TrimRight(c.r.BaseURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", UserAgent())
	if c.r.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.r.Token)
	}
	if workspace != "" {
		req.Header.Set(headerWorkspaceSlug, workspace)
	}
	// The API client's 30s timeout would cut a stream off; ctx ends it instead.
	httpClient := *c.r.GetClient()
	httpClient.Timeout = 0
	resp, err := httpClient.Do(req) //nolint:gosec // G704: the URL is the configured Rumpty API
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return TransportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var env envelope
		msg := resp.Status
		if json.Unmarshal(body, &env) == nil && strings.TrimSpace(env.Message) != "" {
			msg = strings.TrimSpace(env.Message)
		}
		return &Error{StatusCode: resp.StatusCode, Message: msg}
	}
	return readEvents(resp.Body, onEvent)
}

func readEvents(r io.Reader, onEvent func(streamEvent) error) error {
	reader := bufio.NewReaderSize(r, 64*1024)
	var ev streamEvent
	var data bytes.Buffer
	oversized := false
	for {
		line, tooLong, err := readLine(reader, maxEventSize)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read log stream: %w", err)
		}
		if tooLong {
			oversized = true
			continue
		}
		switch {
		case line == "":
			if !oversized && (ev.Name != "" || data.Len() > 0) {
				ev.Data = bytes.Clone(data.Bytes())
				if err := onEvent(ev); err != nil {
					return err
				}
			}
			ev, data, oversized = streamEvent{}, bytes.Buffer{}, false
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			ev.Name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			if data.Len() > maxEventSize {
				oversized = true
			}
		}
	}
}

// readLine returns the next line without its line ending. A line longer than
// limit is read and thrown away, and reported with tooLong.
func readLine(r *bufio.Reader, limit int) (line string, tooLong bool, err error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			return "", false, err
		}
		if !tooLong {
			if len(buf)+len(chunk) > limit {
				tooLong, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if !isPrefix {
			return strings.TrimSuffix(string(buf), "\r"), tooLong, nil
		}
	}
}

// StreamDeploymentRunLogs sends a run's log lines to onLine: the lines so far,
// then new ones as they are written. It returns when ctx ends or the server
// closes the stream.
func (c *Client) StreamDeploymentRunLogs(ctx context.Context, workspace, deploymentUID, runUID string, onLine func(DeploymentLogLine)) error {
	path := "/v1/deployments/" + url.PathEscape(deploymentUID) + "/runs/" + url.PathEscape(runUID) + "/logs/stream"
	return c.streamEvents(ctx, path, workspace, nil, func(ev streamEvent) error {
		if ev.Name != "log" {
			return nil
		}
		var line DeploymentLogLine
		if err := json.Unmarshal(ev.Data, &line); err == nil {
			onLine(line)
		}
		return nil
	})
}

// StreamDeploymentAppLogs sends the running app's output to onLine: recent
// lines, then new ones. Passing the session id from onSession back in on a
// reconnect resumes the same stream.
func (c *Client) StreamDeploymentAppLogs(ctx context.Context, workspace, deploymentUID, sessionID string, onSession func(string), onLine func(DeploymentLogLine)) error {
	path := "/v1/deployments/" + url.PathEscape(deploymentUID) + "/logs/runtime/stream"
	var query url.Values
	if sessionID != "" {
		query = url.Values{"session_id": {sessionID}}
	}
	return c.streamEvents(ctx, path, workspace, query, func(ev streamEvent) error {
		switch ev.Name {
		case "session_id":
			var s struct {
				SessionID string `json:"session_id"`
			}
			if json.Unmarshal(ev.Data, &s) == nil && s.SessionID != "" {
				onSession(s.SessionID)
			}
		case "log":
			var line DeploymentLogLine
			if err := json.Unmarshal(ev.Data, &line); err == nil {
				onLine(line)
			}
		}
		return nil
	})
}

// GetDeploymentRun returns one run of a deployment.
func (c *Client) GetDeploymentRun(ctx context.Context, workspace, deploymentUID, runUID string) (DeploymentRun, error) {
	var data DeploymentRun
	path := "/v1/deployments/" + url.PathEscape(deploymentUID) + "/runs/" + url.PathEscape(runUID)
	err := c.getWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, ""))
	return data, err
}
