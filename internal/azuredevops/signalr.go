package azuredevops

// Azure DevOps SignalR transport. This endpoint is undocumented; keep it isolated from REST.
import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type LiveLines struct {
	BuildID      int
	StepRecordID string
	Lines        []string
}

func (a *Client) getOrgJSON(ctx context.Context, path string, out any) error {
	endpoint := "https://dev.azure.com/" + url.PathEscape(a.Org) + "/_apis/" + path
	request, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+a.Token)
	response, err := a.HTTP.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return fmt.Errorf("GET %s: HTTP %d", path, response.StatusCode)
	}
	return json.NewDecoder(response.Body).Decode(out)
}

func (a *Client) StreamBuild(ctx context.Context, buildID int, send func(LiveLines)) error {
	return a.StreamBuildWithDiagnostics(ctx, buildID, send, nil)
}

// Diagnostics intentionally contain no tokens, query strings, cookies or frame bodies.
func (a *Client) StreamBuildWithDiagnostics(ctx context.Context, buildID int, send func(LiveLines), diagnostic func(string)) error {
	log := func(message string) {
		if diagnostic != nil {
			diagnostic(message)
		}
	}
	log("ConnectionData: requesting")
	// Resolve the organization instance and project GUID required by SignalR.
	var instance struct {
		InstanceID string `json:"instanceId"`
	}
	// These endpoints are organization-scoped, unlike Client.get(), which
	// always inserts the project segment. Project-scoped connectionData returns 404.

	if err := a.getOrgJSON(ctx, "connectionData?api-version=7.1-preview.1", &instance); err != nil {
		return fmt.Errorf("connection data: %w", err)
	}
	log("ConnectionData: OK")
	var project struct {
		ID string `json:"id"`
	}
	if err := a.getOrgJSON(ctx, "projects/"+url.PathEscape(a.Project)+"?api-version=7.1", &project); err != nil {
		return fmt.Errorf("project ID: %w", err)
	}
	log("ProjectId: OK")
	if instance.InstanceID == "" || project.ID == "" {
		return fmt.Errorf("SignalR instance/project ID unavailable")
	}
	contextToken := instance.InstanceID
	log("ContextToken: resolved from connectionData.instanceId")
	// Project ID is the SignalR route scope; instance ID is the context token.
	routeID := project.ID
	if routeID == "" {
		return fmt.Errorf("SignalR project scope ID is empty")
	}
	log("SignalR route: resolved from project.ID")
	base := "https://dev.azure.com/_signalr/" + url.PathEscape(a.Org) + "/_apis/" + url.PathEscape(routeID) + "/signalr"
	connectionData := `[{"name":"builddetailhub"},{"name":"taskagentpoolhub"}]`
	query := url.Values{"clientProtocol": {"1.5"}, "connectionData": {connectionData}, "contextToken": {contextToken}}
	log("Negotiate: requesting (host=dev.azure.com)")
	request, err := http.NewRequestWithContext(ctx, "GET", base+"/negotiate?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+a.Token)
	response, err := a.HTTP.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return fmt.Errorf("SignalR negotiate HTTP %d", response.StatusCode)
	}
	var negotiation struct {
		ConnectionToken string `json:"ConnectionToken"`
		ConnectionID    string `json:"ConnectionId"`
		Url             string `json:"Url"`
	}
	if err = json.NewDecoder(response.Body).Decode(&negotiation); err != nil {
		return err
	}
	log("Negotiate: OK (connection token received; value hidden)")
	if negotiation.ConnectionToken == "" {
		return fmt.Errorf("SignalR negotiate returned no connection token")
	}
	query.Set("transport", "webSockets")
	query.Set("connectionToken", negotiation.ConnectionToken)
	query.Set("tid", "0")
	// Preserve a valid negotiated endpoint for connect and start.
	if negotiation.Url != "" {
		parsed, parseErr := url.Parse(negotiation.Url)
		if parseErr != nil {
			return fmt.Errorf("invalid negotiated SignalR URL: %w", parseErr)
		}
		if parsed.Host != "" && parsed.Host != "dev.azure.com" {
			return fmt.Errorf("unexpected SignalR host %q", parsed.Host)
		}
		if parsed.IsAbs() && parsed.Host == "dev.azure.com" && strings.HasPrefix(parsed.Path, "/_signalr/") {
			base = "https://" + parsed.Host + strings.TrimSuffix(parsed.Path, "/signalr") + "/signalr"
		}
	}
	wsURL := strings.Replace(base, "https://", "wss://", 1) + "/connect?" + query.Encode()
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+a.Token)
	headers.Set("Sec-WebSocket-Protocol", "Bearer, "+a.Token)
	log("WebSocket: connecting (token hidden)")
	conn, resp, err := (&websocket.Dialer{HandshakeTimeout: 15 * time.Second}).DialContext(ctx, wsURL, headers)
	if err != nil {
		if resp != nil {
			return fmt.Errorf("SignalR connect HTTP %d", resp.StatusCode)
		}
		return err
	}
	log("WebSocket: connected")
	defer conn.Close()
	go func() { <-ctx.Done(); conn.Close() }()
	log("Start: requesting")
	start, err := http.NewRequestWithContext(ctx, "GET", base+"/start?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	start.Header.Set("Authorization", "Bearer "+a.Token)
	started, err := a.HTTP.Do(start)
	if err != nil {
		return err
	}
	started.Body.Close()
	if started.StatusCode != 200 {
		return fmt.Errorf("SignalR start HTTP %d", started.StatusCode)
	}
	log("Start: OK")
	subscribe := map[string]any{"H": "builddetailhub", "M": "WatchBuild", "A": []any{project.ID, buildID}, "I": "1"}
	if err = conn.WriteJSON(subscribe); err != nil {
		return err
	}
	log("WatchBuild: sent")
	log("Waiting for events")
	return readSignalREvents(conn, buildID, send, log)
}

func readSignalREvents(conn *websocket.Conn, buildID int, send func(LiveLines), log func(string)) error {
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			log("WebSocket read failed: " + safeSignalRError(err))
			return fmt.Errorf("SignalR read: %s", safeSignalRError(err))
		}
		var frame struct {
			M []struct {
				H string            `json:"H"`
				M string            `json:"M"`
				A []json.RawMessage `json:"A"`
			} `json:"M"`
			E string          `json:"E"`
			I string          `json:"I"`
			H bool            `json:"H"`
			R json.RawMessage `json:"R"`
		}
		if json.Unmarshal(raw, &frame) != nil {
			log("Frame: invalid JSON")
			continue
		}
		if frame.E != "" {
			message := safeHubError(frame.E)
			log("Hub invocation " + safeInvocationID(frame.I) + " failed: " + message)
			return fmt.Errorf("SignalR hub invocation %s: %s", safeInvocationID(frame.I), message)
		}
		if frame.I != "" && frame.E == "" {
			log("Hub invocation " + safeInvocationID(frame.I) + ": acknowledged")
		}
		if len(frame.M) == 0 && frame.I == "" {
			log("Frame: control/keep-alive")
		}
		for _, event := range frame.M {
			// Only protocol metadata. Unknown event names are not printed because
			// arbitrary server-controlled strings could contain sensitive information.
			log("Event: " + safeSignalREventName(event.H, event.M))
			if !strings.EqualFold(event.M, "logConsoleLines") || len(event.A) == 0 {
				continue
			}
			var payload struct {
				BuildID      int      `json:"buildId"`
				StepRecordID string   `json:"stepRecordId"`
				Lines        []string `json:"lines"`
			}
			if json.Unmarshal(event.A[0], &payload) != nil || payload.BuildID != buildID || len(payload.Lines) == 0 {
				continue
			}
			send(LiveLines{BuildID: payload.BuildID, StepRecordID: payload.StepRecordID, Lines: payload.Lines})
		}
	}
}

func safeSignalRError(err error) string {
	if err == nil {
		return "none"
	}
	if err == context.Canceled {
		return "context canceled"
	}
	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		return "WebSocket closed"
	}
	if strings.Contains(strings.ToLower(err.Error()), "eof") {
		return "EOF"
	}
	return fmt.Sprintf("%T", err) // Avoid leaking URL, token or headers from error strings.
}

// Only allow short diagnostic text. Remove tokens and URLs before reporting.
var hubSecretPattern = regexp.MustCompile(`(?i)(bearer\s+\S+|connectiontoken\s*[:=]\s*\S+|authorization\s*[:=]\s*\S+|https?://\S+)`)

func safeHubError(message string) string {
	message = hubSecretPattern.ReplaceAllString(message, "[redacted]")
	message = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, message)
	if len(message) > 300 {
		message = message[:300] + "..."
	}
	return message
}

func safeInvocationID(id string) string {
	if len(id) > 16 {
		return "unknown"
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return "unknown"
		}
	}
	if id == "" {
		return "unknown"
	}
	return id
}

// Only log known Azure DevOps SignalR event names, never event arguments.
func safeSignalREventName(hub, event string) string {
	switch strings.ToLower(hub) {
	case "builddetailhub":
		switch strings.ToLower(event) {
		case "logconsolelines":
			return "builddetailhub.logConsoleLines"
		case "timelinerecordsupdated":
			return "builddetailhub.timelineRecordsUpdated"
		case "buildupdated":
			return "builddetailhub.buildUpdated"
		case "buildupdated2":
			return "builddetailhub.buildUpdated2"
		case "timelineupdated":
			return "builddetailhub.timelineUpdated"
		case "jobassigned":
			return "builddetailhub.JobAssigned"
		case "jobstarted":
			return "builddetailhub.JobStarted"
		case "jobcompleted":
			return "builddetailhub.JobCompleted"
		}
	case "taskagentpoolhub":
		if strings.EqualFold(event, "notifyAgentRequestQueued") {
			return "taskagentpoolhub.notifyAgentRequestQueued"
		}
	}
	return "other (name suppressed)"
}
