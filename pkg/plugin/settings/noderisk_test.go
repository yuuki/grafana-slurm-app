package settings

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

// multiClusterJSON is a multi-cluster settings object with the given
// nodeRisk value on its only cluster ("" leaves the key out).
func multiClusterJSON(nodeRisk string) []byte {
	cluster := `{"id":"cluster-a","displayName":"Cluster A","connectionId":"default","slurmClusterName":"cluster_a","metricsDatasourceUid":"prom"`
	if nodeRisk != "" {
		cluster += `,"nodeRisk":` + nodeRisk
	}
	cluster += `}`
	return []byte(`{"connections":[{"id":"default","dbHost":"db:3306","dbUser":"slurm","securePasswordRef":"dbPassword"}],"clusters":[` + cluster + `]}`)
}

const legacyJSON = `{"dbHost":"legacy-db:3306","dbName":"slurm_acct_db","dbUser":"slurm","clusterName":"cluster_a","promDatasourceUid":"prom-legacy"}`

func parseJSON(t *testing.T, jsonData []byte, secure map[string]string) (*Settings, error) {
	t.Helper()
	return Parse(backend.AppInstanceSettings{JSONData: jsonData, DecryptedSecureJSONData: secure})
}

func mustParse(t *testing.T, jsonData []byte, secure map[string]string) *Settings {
	t.Helper()
	s, err := parseJSON(t, jsonData, secure)
	if err != nil {
		t.Fatalf("Parse(%s) returned error: %v", jsonData, err)
	}
	return s
}

// The feature must not change what an existing settings object parses to:
// both shapes load with no node risk block, and the parsed clusters equal
// the ones the same object produced before the block existed.
func TestNodeRiskAbsentLeavesBothSettingsShapesUnchanged(t *testing.T) {
	multi := mustParse(t, multiClusterJSON(""), map[string]string{"dbPassword": "pw"})
	wantMulti := ClusterProfile{
		ID:                    "cluster-a",
		DisplayName:           "Cluster A",
		ConnectionID:          "default",
		SlurmClusterName:      "cluster_a",
		MetricsDatasourceUID:  "prom",
		MetricsType:           MetricsTypePrometheus,
		AggregationNodeLabels: []string{"host.name", "instance"},
		InstanceLabel:         "instance",
		NodeMatcherMode:       NodeMatcherHostPort,
		DefaultTemplateID:     "overview",
	}
	if len(multi.Clusters) != 1 || !reflect.DeepEqual(multi.Clusters[0], wantMulti) {
		t.Fatalf("multi-cluster shape parsed to %+v, want %+v", multi.Clusters, wantMulti)
	}

	legacy := mustParse(t, []byte(legacyJSON), map[string]string{"dbPassword": "pw"})
	wantLegacy := ClusterProfile{
		ID:                    "cluster_a",
		DisplayName:           "cluster_a",
		ConnectionID:          "default",
		SlurmClusterName:      "cluster_a",
		MetricsDatasourceUID:  "prom-legacy",
		MetricsType:           MetricsTypePrometheus,
		AggregationNodeLabels: []string{"host.name", "instance"},
		InstanceLabel:         "instance",
		NodeMatcherMode:       NodeMatcherHostPort,
		DefaultTemplateID:     "overview",
	}
	if len(legacy.Clusters) != 1 || !reflect.DeepEqual(legacy.Clusters[0], wantLegacy) {
		t.Fatalf("legacy shape migrated to %+v, want %+v", legacy.Clusters, wantLegacy)
	}
	for _, s := range []*Settings{multi, legacy} {
		if s.Clusters[0].NodeRisk.Active() || s.Clusters[0].NodeRisk.WebhookActive() {
			t.Fatalf("node risk is active without a nodeRisk block: %+v", s.Clusters[0].NodeRisk)
		}
	}
}

// The legacy single-cluster shape has no cluster object, so it cannot carry
// the block: a stray top-level nodeRisk key (and stray secrets) change
// nothing about the migrated cluster.
func TestNodeRiskIsIgnoredOnTheLegacyShape(t *testing.T) {
	withBlock := strings.TrimSuffix(legacyJSON, "}") +
		`,"nodeRisk":{"enabled":true,"prometheusUrl":"http://prometheus:9090","webhook":{"enabled":true,"url":"https://hooks.example.com/x"}}}`
	got := mustParse(t, []byte(withBlock), map[string]string{
		"dbPassword": "pw",
		NodeRiskPrometheusPasswordKey("cluster_a"): "secret-a",
		NodeRiskWebhookTokenKey("cluster_a"):       "secret-b",
	})
	want := mustParse(t, []byte(legacyJSON), map[string]string{"dbPassword": "pw"})
	if !reflect.DeepEqual(got.Clusters, want.Clusters) || !reflect.DeepEqual(got.Connections, want.Connections) {
		t.Fatalf("legacy shape with a nodeRisk key parsed to %+v, want %+v", got.Clusters, want.Clusters)
	}
	if got.Clusters[0].NodeRisk != nil {
		t.Fatalf("legacy cluster has a node risk block: %+v", got.Clusters[0].NodeRisk)
	}
}

func TestNodeRiskEnabledGetsDefaults(t *testing.T) {
	s := mustParse(t, multiClusterJSON(`{"enabled":true,"prometheusUrl":"http://prometheus:9090","webhook":{"enabled":true,"url":"https://hooks.example.com/slurm"}}`), nil)
	config := s.Clusters[0].NodeRisk
	if !config.Active() || !config.WebhookActive() {
		t.Fatalf("node risk or its webhook is not active: %+v", config)
	}
	if config.LookbackMinutes != 60 || config.HistoryDays != 7 {
		t.Fatalf("lookbackMinutes = %d, historyDays = %d, want 60 and 7", config.LookbackMinutes, config.HistoryDays)
	}
	if !reflect.DeepEqual(config.Signals, DefaultNodeRiskSignals()) {
		t.Fatalf("signals = %+v, want the defaults", config.Signals)
	}
	if config.Webhook.MinIntervalSeconds != 3600 || config.Webhook.AllowEditors {
		t.Fatalf("webhook = %+v, want a 3600 s interval and editors not allowed", config.Webhook)
	}
}

func TestNodeRiskKeepsConfiguredValues(t *testing.T) {
	s := mustParse(t, multiClusterJSON(`{
		"enabled":true,"prometheusUrl":"https://metrics.example.com/select/0/prometheus","prometheusUser":"reader",
		"lookbackMinutes":15,"historyDays":3,
		"signals":[{"id":"link_down","name":"Link down","expr":"increase(link_down_total{${filter}}[${window}])","warningAbove":0,"criticalAbove":2.5}],
		"webhook":{"enabled":true,"url":"http://127.0.0.1:9095/hook","minIntervalSeconds":120,"allowEditors":true}}`), nil)
	config := s.Clusters[0].NodeRisk
	if config.PrometheusURL != "https://metrics.example.com/select/0/prometheus" || config.PrometheusUser != "reader" ||
		config.LookbackMinutes != 15 || config.HistoryDays != 3 {
		t.Fatalf("config = %+v", config)
	}
	if len(config.Signals) != 1 || config.Signals[0].ID != "link_down" ||
		*config.Signals[0].WarningAbove != 0 || *config.Signals[0].CriticalAbove != 2.5 {
		t.Fatalf("signals = %+v", config.Signals)
	}
	if config.Webhook.URL != "http://127.0.0.1:9095/hook" || config.Webhook.MinIntervalSeconds != 120 || !config.Webhook.AllowEditors {
		t.Fatalf("webhook = %+v", config.Webhook)
	}
}

// A block that is present but not enabled is inert: it is not validated,
// gets no defaults and turns nothing on, so an administrator can keep a
// draft without affecting the cluster.
func TestNodeRiskDisabledBlockIsInert(t *testing.T) {
	for _, block := range []string{
		`{}`,
		`{"enabled":false}`,
		`{"enabled":false,"prometheusUrl":"ftp://nope","lookbackMinutes":-5,"signals":[{"id":"BAD ID"}],"webhook":{"enabled":true,"url":"http://example.com/plain"}}`,
	} {
		s := mustParse(t, multiClusterJSON(block), nil)
		config := s.Clusters[0].NodeRisk
		if config.Active() || config.WebhookActive() {
			t.Fatalf("block %s: node risk is active", block)
		}
		if config.LookbackMinutes > 0 || config.HistoryDays != 0 {
			t.Fatalf("block %s: a disabled block got defaults: %+v", block, config)
		}
	}
}

func TestNodeRiskValidation(t *testing.T) {
	const okURL = `"prometheusUrl":"http://prometheus:9090"`
	signal := func(fields string) string {
		return `{"enabled":true,` + okURL + `,"signals":[` + fields + `]}`
	}
	webhook := func(fields string) string {
		return `{"enabled":true,` + okURL + `,"webhook":{"enabled":true,` + fields + `}}`
	}
	manySignals := func(n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = `{"id":"s` + string(rune('a'+i)) + `","name":"n","expr":"up","warningAbove":0}`
		}
		return signal(strings.Join(items, ","))
	}

	tests := []struct {
		name    string
		block   string
		wantErr string // "" means valid
	}{
		{"minimal", `{"enabled":true,` + okURL + `}`, ""},
		{"https with path prefix", `{"enabled":true,"prometheusUrl":"https://metrics.example.com/prometheus/"}`, ""},
		{"missing url", `{"enabled":true}`, "prometheusUrl is required"},
		{"blank url", `{"enabled":true,"prometheusUrl":"  "}`, "prometheusUrl is required"},
		{"relative url", `{"enabled":true,"prometheusUrl":"/api/v1"}`, "absolute http or https URL"},
		{"other scheme", `{"enabled":true,"prometheusUrl":"ftp://prometheus:9090"}`, "absolute http or https URL"},
		{"file scheme", `{"enabled":true,"prometheusUrl":"file:///etc/passwd"}`, "absolute http or https URL"},
		{"port without host", `{"enabled":true,"prometheusUrl":"http://:9090"}`, "absolute http or https URL"},
		{"credentials in url", `{"enabled":true,"prometheusUrl":"http://reader:pw@prometheus:9090"}`, "must not contain credentials"},
		{"user only in url", `{"enabled":true,"prometheusUrl":"http://reader@prometheus:9090"}`, "must not contain credentials"},
		{"query in url", `{"enabled":true,"prometheusUrl":"http://prometheus:9090/?token=x"}`, "must not contain a query"},
		{"empty query in url", `{"enabled":true,"prometheusUrl":"http://prometheus:9090/?"}`, "must not contain a query"},
		{"fragment in url", `{"enabled":true,"prometheusUrl":"http://prometheus:9090/#x"}`, "must not contain a query or a fragment"},
		{"user with colon", `{"enabled":true,` + okURL + `,"prometheusUser":"a:b"}`, "prometheusUser"},
		{"user with newline", `{"enabled":true,` + okURL + `,"prometheusUser":"a\nb"}`, "prometheusUser"},
		{"lookback too small", `{"enabled":true,` + okURL + `,"lookbackMinutes":-1}`, "lookbackMinutes"},
		{"lookback too large", `{"enabled":true,` + okURL + `,"lookbackMinutes":1441}`, "lookbackMinutes"},
		{"lookback at the bound", `{"enabled":true,` + okURL + `,"lookbackMinutes":1440}`, ""},
		{"history too small", `{"enabled":true,` + okURL + `,"historyDays":-1}`, "historyDays"},
		{"history too large", `{"enabled":true,` + okURL + `,"historyDays":31}`, "historyDays"},
		{"history at the bound", `{"enabled":true,` + okURL + `,"historyDays":30}`, ""},

		{"signal ok", signal(`{"id":"a_1","name":"A","expr":"up{${filter}}[${window}]","criticalAbove":0}`), ""},
		{"16 signals", manySignals(16), ""},
		{"17 signals", manySignals(17), "at most 16 signals"},
		{"signal id uppercase", signal(`{"id":"Bad","name":"A","expr":"up","warningAbove":0}`), "signal id"},
		{"signal id with quote", signal(`{"id":"a'b","name":"A","expr":"up","warningAbove":0}`), "signal id"},
		{"signal id empty", signal(`{"id":"","name":"A","expr":"up","warningAbove":0}`), "signal id"},
		{"signal id too long", signal(`{"id":"a` + strings.Repeat("b", 40) + `","name":"A","expr":"up","warningAbove":0}`), "signal id"},
		{"signal id twice", signal(`{"id":"a","name":"A","expr":"up","warningAbove":0},{"id":"a","name":"B","expr":"up","warningAbove":0}`), "used twice"},
		{"signal name empty", signal(`{"id":"a","name":" ","expr":"up","warningAbove":0}`), "name must be"},
		{"signal name too long", signal(`{"id":"a","name":"` + strings.Repeat("n", 81) + `","expr":"up","warningAbove":0}`), "name must be"},
		{"signal name with newline", signal(`{"id":"a","name":"A\nB","expr":"up","warningAbove":0}`), "name must be"},
		{"signal expr empty", signal(`{"id":"a","name":"A","expr":"","warningAbove":0}`), "expr must be"},
		{"signal expr too long", signal(`{"id":"a","name":"A","expr":"` + strings.Repeat("u", 2001) + `","warningAbove":0}`), "expr must be"},
		{"signal expr with control character", signal(`{"id":"a","name":"A","expr":"up\u0000","warningAbove":0}`), "control characters"},
		{"signal expr with newline", signal(`{"id":"a","name":"A","expr":"up\n or\tup","warningAbove":0}`), ""},
		{"signal expr unknown placeholder", signal(`{"id":"a","name":"A","expr":"up{${matcher}}","warningAbove":0}`), "unknown placeholder ${matcher}"},
		{"signal expr empty placeholder", signal(`{"id":"a","name":"A","expr":"up{${}}","warningAbove":0}`), "unknown placeholder ${}"},
		{"signal without threshold", signal(`{"id":"a","name":"A","expr":"up"}`), "needs warningAbove, criticalAbove or both"},
		{"signal critical below warning", signal(`{"id":"a","name":"A","expr":"up","warningAbove":5,"criticalAbove":1}`), "criticalAbove must not be below warningAbove"},
		{"signal equal thresholds", signal(`{"id":"a","name":"A","expr":"up","warningAbove":1,"criticalAbove":1}`), ""},
		{"signal negative threshold", signal(`{"id":"a","name":"A","expr":"up","warningAbove":-1}`), ""},

		{"webhook https", webhook(`"url":"https://hooks.example.com/slurm/node-risk"`), ""},
		{"webhook http loopback name", webhook(`"url":"http://localhost:9095/hook"`), ""},
		{"webhook http loopback v4", webhook(`"url":"http://127.0.0.1:9095/hook"`), ""},
		{"webhook http loopback v6", webhook(`"url":"http://[::1]:9095/hook"`), ""},
		{"webhook missing url", webhook(`"url":""`), "webhook url is required"},
		{"webhook plain http", webhook(`"url":"http://hooks.example.com/slurm"`), "must use https"},
		{"webhook plain http private address", webhook(`"url":"http://10.0.0.5/hook"`), "must use https"},
		{"webhook http to a name that starts like localhost", webhook(`"url":"http://localhost.example.com/hook"`), "must use https"},
		{"webhook http to a decimal loopback", webhook(`"url":"http://2130706433/hook"`), "must use https"},
		{"webhook other scheme", webhook(`"url":"gopher://hooks.example.com/"`), "absolute https URL"},
		{"webhook relative", webhook(`"url":"/hook"`), "absolute https URL"},
		{"webhook credentials", webhook(`"url":"https://user:token@hooks.example.com/"`), "must not contain credentials"},
		{"webhook query", webhook(`"url":"https://hooks.example.com/?token=abc"`), "must not contain a query"},
		{"webhook fragment", webhook(`"url":"https://hooks.example.com/#abc"`), "must not contain a query or a fragment"},
		{"webhook interval too short", webhook(`"url":"https://hooks.example.com/","minIntervalSeconds":59`), "minIntervalSeconds"},
		{"webhook interval too long", webhook(`"url":"https://hooks.example.com/","minIntervalSeconds":86401`), "minIntervalSeconds"},
		{"webhook interval at the bound", webhook(`"url":"https://hooks.example.com/","minIntervalSeconds":60`), ""},
		{"webhook disabled is not validated", `{"enabled":true,` + okURL + `,"webhook":{"enabled":false,"url":"http://example.com/"}}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := parseJSON(t, multiClusterJSON(tt.block), nil)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Parse returned error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Parse accepted the block, want an error containing %q; config = %+v", tt.wantErr, s.Clusters[0].NodeRisk)
			}
			if !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "cluster cluster-a") {
				t.Fatalf("error = %q, want it to name the cluster and contain %q", err, tt.wantErr)
			}
		})
	}
}

// JSON cannot carry NaN or an infinity, so the threshold check is tested on
// the type directly.
func TestNodeRiskSignalRejectsNonFiniteThresholds(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		signal := NodeRiskSignal{ID: "a", Name: "A", Expr: "up", WarningAbove: &value}
		if err := signal.validate(); err == nil || !strings.Contains(err.Error(), "finite") {
			t.Fatalf("validate() with threshold %v = %v, want a finite-number error", value, err)
		}
	}
}

// The secrets have fixed keys derived from the cluster ID. They are read
// only from those keys and never serialized with the settings.
func TestNodeRiskSecretsComeFromFixedKeysAndStayOutOfJSON(t *testing.T) {
	block := `{"enabled":true,"prometheusUrl":"http://prometheus:9090","webhook":{"enabled":true,"url":"https://hooks.example.com/"}}`
	s := mustParse(t, multiClusterJSON(block), map[string]string{
		"dbPassword":                           "db-secret",
		"nodeRiskPrometheusPassword.cluster-a": "prom-secret",
		"nodeRiskWebhookToken.cluster-a":       "hook-secret",
		"nodeRiskWebhookToken.cluster-b":       "other-cluster-secret",
	})
	config := s.Clusters[0].NodeRisk
	if config.PrometheusPassword != "prom-secret" || config.Webhook.Token != "hook-secret" {
		t.Fatalf("secrets = %q and %q, want prom-secret and hook-secret", config.PrometheusPassword, config.Webhook.Token)
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}
	for _, secret := range []string{"prom-secret", "hook-secret", "db-secret", "other-cluster-secret"} {
		if bytes.Contains(out, []byte(secret)) {
			t.Fatalf("serialized settings contain the secret %q: %s", secret, out)
		}
	}

	// Without stored secrets the fields stay empty; in particular the
	// database password is never used in their place.
	s = mustParse(t, multiClusterJSON(block), map[string]string{"dbPassword": "db-secret"})
	config = s.Clusters[0].NodeRisk
	if config.PrometheusPassword != "" || config.Webhook.Token != "" {
		t.Fatalf("secrets = %q and %q without stored secrets, want none", config.PrometheusPassword, config.Webhook.Token)
	}
}

// The block has no field that names a secureJsonData key, so settings
// cannot point the feature at another secret. Fields that look like such a
// reference are ignored.
func TestNodeRiskHasNoConfigurableSecretReference(t *testing.T) {
	block := `{"enabled":true,"prometheusUrl":"http://prometheus:9090","securePasswordRef":"dbPassword","prometheusPassword":"inline",
		"webhook":{"enabled":true,"url":"https://hooks.example.com/","secureTokenRef":"dbPassword","token":"inline"}}`
	s := mustParse(t, multiClusterJSON(block), map[string]string{"dbPassword": "db-secret"})
	config := s.Clusters[0].NodeRisk
	if config.PrometheusPassword != "" || config.Webhook.Token != "" {
		t.Fatalf("secrets = %q and %q, want none: jsonData must not supply or select a secret", config.PrometheusPassword, config.Webhook.Token)
	}
}

func TestDefaultNodeRiskSignalsAreValid(t *testing.T) {
	signals := DefaultNodeRiskSignals()
	if err := validateNodeRiskSignals(signals); err != nil {
		t.Fatalf("the default signals are invalid: %v", err)
	}
	metricName := regexp.MustCompile(`\b(?:DCGM_[A-Z0-9_]+|node_[a-z0-9_]+)\b`)
	for _, signal := range signals {
		if !strings.Contains(signal.Expr, NodeRiskFilterPlaceholder) || !strings.Contains(signal.Expr, NodeRiskWindowPlaceholder) {
			t.Errorf("default signal %s does not use both placeholders: %s", signal.ID, signal.Expr)
		}
		// Every selector carries the cluster filter and the window, so a
		// default never reads another cluster's series or an unbounded range.
		names := metricName.FindAllString(signal.Expr, -1)
		selectors := strings.Count(signal.Expr, "{"+NodeRiskFilterPlaceholder+"}["+NodeRiskWindowPlaceholder+"]")
		if len(names) == 0 || len(names) != selectors {
			t.Errorf("default signal %s has %d metric names and %d filtered, windowed selectors: %s", signal.ID, len(names), selectors, signal.Expr)
		}
	}

	// Each call returns its own thresholds: changing one result must not
	// change the next.
	*signals[0].WarningAbove = 99
	if *DefaultNodeRiskSignals()[0].WarningAbove != 0 {
		t.Fatalf("DefaultNodeRiskSignals shares threshold pointers between calls")
	}
}

func TestEffectiveSignals(t *testing.T) {
	var none *NodeRiskConfig
	if got := none.EffectiveSignals(); len(got) != len(DefaultNodeRiskSignals()) {
		t.Fatalf("nil config has %d effective signals, want the defaults", len(got))
	}
	zero := 0.0
	custom := &NodeRiskConfig{Signals: []NodeRiskSignal{{ID: "x", Name: "X", Expr: "up", WarningAbove: &zero}}}
	if got := custom.EffectiveSignals(); len(got) != 1 || got[0].ID != "x" {
		t.Fatalf("effective signals = %+v, want the configured one", got)
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost":             true,
		"LOCALHOST":             true,
		"127.0.0.1":             true,
		"127.8.9.10":            true,
		"::1":                   true,
		"localhost.example.com": false,
		"example.com":           false,
		"10.0.0.1":              false,
		"169.254.169.254":       false,
		"0.0.0.0":               false,
		"":                      false,
	} {
		if got := IsLoopbackHost(host); got != want {
			t.Errorf("IsLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}
