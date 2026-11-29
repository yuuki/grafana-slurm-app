package settings

import (
	"bytes"
	"encoding/json"
	"net/url"
	"reflect"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
)

// FuzzParseNodeRisk feeds an arbitrary nodeRisk value to Parse, once as the
// block of a cluster in the multi-cluster shape and once as a stray key of
// the legacy single-cluster shape.
func FuzzParseNodeRisk(f *testing.F) {
	for _, seed := range []string{
		``,
		`null`,
		`{}`,
		`{"enabled":true}`,
		`{"enabled":true,"prometheusUrl":"http://prometheus:9090"}`,
		`{"enabled":true,"prometheusUrl":"https://metrics.example.com/prometheus","prometheusUser":"reader","lookbackMinutes":15,"historyDays":3}`,
		`{"enabled":true,"prometheusUrl":"http://prometheus:9090","signals":[{"id":"link_down","name":"Link down","expr":"increase(x{${filter}}[${window}])","warningAbove":0,"criticalAbove":3}]}`,
		`{"enabled":true,"prometheusUrl":"http://prometheus:9090","signals":[{"id":"a","name":"A","expr":"up{${matcher}}","warningAbove":0}]}`,
		`{"enabled":true,"prometheusUrl":"http://prometheus:9090","webhook":{"enabled":true,"url":"https://hooks.example.com/slurm","minIntervalSeconds":600,"allowEditors":true}}`,
		`{"enabled":true,"prometheusUrl":"http://prometheus:9090","webhook":{"enabled":true,"url":"http://example.com/plain"}}`,
		`{"enabled":true,"prometheusUrl":"http://prometheus:9090","webhook":{"enabled":true,"url":"http://[::1]:9095/hook"}}`,
		`{"enabled":true,"prometheusUrl":"http://user:pw@prometheus:9090","webhook":{"enabled":true,"url":"https://u:p@hooks.example.com/?t=1#f"}}`,
		`{"enabled":false,"prometheusUrl":"ftp://x","signals":[{"id":"BAD"}],"webhook":{"enabled":true,"url":"x"}}`,
		`{"enabled":"yes","signals":"all","webhook":[]}`,
		`[1,2,3]`,
		`"on"`,
	} {
		f.Add([]byte(seed))
	}

	previous := log.DefaultLogger
	log.DefaultLogger = log.NewNullLogger()
	f.Cleanup(func() { log.DefaultLogger = previous })

	secure := map[string]string{
		"dbPassword": fuzzSecret,
		NodeRiskPrometheusPasswordKey("cluster-a"): fuzzSecret,
		NodeRiskWebhookTokenKey("cluster-a"):       fuzzSecret,
		NodeRiskPrometheusPasswordKey("cluster_a"): fuzzSecret,
		NodeRiskWebhookTokenKey("cluster_a"):       fuzzSecret,
	}
	parse := func(jsonData []byte) (*Settings, error) {
		return Parse(backend.AppInstanceSettings{JSONData: jsonData, DecryptedSecureJSONData: secure})
	}
	baseline, err := parse(multiClusterJSON(""))
	if err != nil {
		f.Fatalf("the settings without a nodeRisk block do not parse: %v", err)
	}
	legacyBaseline, err := parse([]byte(legacyJSON))
	if err != nil {
		f.Fatalf("the legacy settings do not parse: %v", err)
	}

	f.Fuzz(func(t *testing.T, block []byte) {
		if bytes.Contains(block, []byte(fuzzSecret)) || len(bytes.TrimSpace(block)) == 0 {
			return
		}

		// Multi-cluster shape: the block either makes Parse fail, or it
		// yields settings within the bounds that only differ from the
		// baseline in the block itself.
		s, err := parse(multiClusterJSON(string(block)))
		if err != nil {
			if s != nil {
				t.Fatalf("Parse returned settings with an error: %v", err)
			}
		} else {
			if err := s.Validate(); err != nil {
				t.Fatalf("Parse returned settings that fail Validate: %v", err)
			}
			if len(s.Clusters) != 1 {
				// The block closed the cluster object and opened another
				// JSON value; that is a different document, not a block.
				return
			}
			checkNodeRiskBounds(t, s.Clusters[0].NodeRisk)
			cluster := s.Clusters[0]
			cluster.NodeRisk = nil
			if !reflect.DeepEqual(cluster, baseline.Clusters[0]) && json.Valid(block) {
				t.Fatalf("the nodeRisk block changed other cluster fields: %+v, want %+v", cluster, baseline.Clusters[0])
			}
			out, err := json.Marshal(s)
			if err != nil {
				t.Fatalf("marshal settings: %v", err)
			}
			if bytes.Contains(out, []byte(fuzzSecret)) {
				t.Fatalf("serialized settings leak a secret: %s", out)
			}
		}

		// Legacy shape: a nodeRisk key never changes the migrated cluster.
		if !json.Valid(block) {
			return
		}
		legacy, err := parse([]byte(legacyJSON[:len(legacyJSON)-1] + `,"nodeRisk":` + string(block) + `}`))
		if err != nil {
			t.Fatalf("a nodeRisk key made the legacy settings fail: %v", err)
		}
		if !reflect.DeepEqual(legacy.Clusters, legacyBaseline.Clusters) || !reflect.DeepEqual(legacy.Connections, legacyBaseline.Connections) {
			t.Fatalf("a nodeRisk key changed the migrated legacy cluster: %+v", legacy.Clusters)
		}
	})
}

// checkNodeRiskBounds asserts the bounds every active block must satisfy
// after Parse; the evaluation and the webhook rely on them.
func checkNodeRiskBounds(t *testing.T, config *NodeRiskConfig) {
	t.Helper()
	if !config.Active() {
		return
	}
	parsed, err := url.Parse(config.PrometheusURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		t.Fatalf("active block has prometheusUrl %q", config.PrometheusURL)
	}
	if config.LookbackMinutes < 1 || config.LookbackMinutes > NodeRiskMaxLookbackMinutes ||
		config.HistoryDays < 1 || config.HistoryDays > NodeRiskMaxHistoryDays {
		t.Fatalf("active block has lookbackMinutes %d, historyDays %d", config.LookbackMinutes, config.HistoryDays)
	}
	if len(config.Signals) < 1 || len(config.Signals) > NodeRiskMaxSignals {
		t.Fatalf("active block has %d signals", len(config.Signals))
	}
	seen := map[string]bool{}
	for _, signal := range config.Signals {
		if !nodeRiskSignalIDPattern.MatchString(signal.ID) || seen[signal.ID] {
			t.Fatalf("active block has the signal id %q (seen before: %v)", signal.ID, seen[signal.ID])
		}
		seen[signal.ID] = true
		if signal.WarningAbove == nil && signal.CriticalAbove == nil {
			t.Fatalf("signal %s has no threshold", signal.ID)
		}
		if len(signal.Expr) == 0 || len(signal.Expr) > NodeRiskMaxExprBytes {
			t.Fatalf("signal %s has an expression of %d bytes", signal.ID, len(signal.Expr))
		}
	}
	if !config.WebhookActive() {
		return
	}
	hook, err := url.Parse(config.Webhook.URL)
	if err != nil || hook.User != nil || hook.RawQuery != "" || hook.Fragment != "" {
		t.Fatalf("active webhook has url %q", config.Webhook.URL)
	}
	if hook.Scheme != "https" && (hook.Scheme != "http" || !IsLoopbackHost(hook.Hostname())) {
		t.Fatalf("active webhook has url %q: not https and not http to loopback", config.Webhook.URL)
	}
	if config.Webhook.MinIntervalSeconds < NodeRiskMinWebhookIntervalSeconds || config.Webhook.MinIntervalSeconds > NodeRiskMaxWebhookIntervalSeconds {
		t.Fatalf("active webhook has minIntervalSeconds %d", config.Webhook.MinIntervalSeconds)
	}
}
