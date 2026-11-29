package settings

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Bounds of the node risk configuration. They bound the work of one
// evaluation: the number of queries, the time each query looks back and the
// number of job rows read for the failure history.
const (
	NodeRiskMaxSignals             = 16
	NodeRiskDefaultLookbackMinutes = 60
	NodeRiskMaxLookbackMinutes     = 24 * 60
	NodeRiskDefaultHistoryDays     = 7
	NodeRiskMaxHistoryDays         = 30
	NodeRiskMaxExprBytes           = 2000
	NodeRiskMaxNameBytes           = 80

	NodeRiskDefaultWebhookIntervalSeconds = 3600
	NodeRiskMinWebhookIntervalSeconds     = 60
	NodeRiskMaxWebhookIntervalSeconds     = 24 * 3600
)

// Placeholders of a signal expression. The backend replaces them in one
// pass, so a replacement value is never scanned for placeholders again.
const (
	// NodeRiskFilterPlaceholder becomes the cluster's metrics filter matcher
	// (for example zone="cluster-a"), or nothing when the cluster has none.
	NodeRiskFilterPlaceholder = "${filter}"
	// NodeRiskWindowPlaceholder becomes the lookback window as a PromQL
	// duration (for example 60m).
	NodeRiskWindowPlaceholder = "${window}"
)

// NodeRiskConfig is a cluster's optional configuration of the node risk
// evaluation (live telemetry signals joined with the failure history) on
// the Node Health page. The feature is off unless Enabled is true: a
// cluster without the block, or with a disabled block, behaves exactly as
// before the feature existed.
type NodeRiskConfig struct {
	Enabled bool `json:"enabled"`
	// PrometheusURL is the base URL of a Prometheus-compatible HTTP API
	// that the backend queries directly (the backend cannot use Grafana's
	// datasources). The path "/api/v1/query" is appended to it.
	PrometheusURL string `json:"prometheusUrl"`
	// PrometheusUser selects HTTP basic authentication with
	// PrometheusPassword. When it is empty and a password is stored, the
	// password is sent as a bearer token.
	PrometheusUser string `json:"prometheusUser,omitempty"`
	// LookbackMinutes is the value of the ${window} placeholder.
	LookbackMinutes int `json:"lookbackMinutes,omitempty"`
	// HistoryDays is the length of the failure history window, ending at
	// the evaluation time.
	HistoryDays int `json:"historyDays,omitempty"`
	// Signals replaces the default signals when it is not empty.
	Signals []NodeRiskSignal `json:"signals,omitempty"`
	Webhook *NodeRiskWebhook `json:"webhook,omitempty"`

	// PrometheusPassword comes from secureJsonData (NodeRiskPrometheusPasswordKey).
	PrometheusPassword string `json:"-"`
}

// NodeRiskSignal is one telemetry signal: a PromQL expression that returns
// one or more series per node, and the thresholds its value is compared
// with. The value of a node is the largest value among the node's series.
type NodeRiskSignal struct {
	// ID is a stable identifier; it appears in evidence, in the drain
	// reason and in the webhook payload.
	ID string `json:"id"`
	// Name is the label shown in the UI.
	Name string `json:"name"`
	// Expr is a PromQL instant vector expression. It may use the
	// placeholders NodeRiskFilterPlaceholder and NodeRiskWindowPlaceholder.
	Expr string `json:"expr"`
	// WarningAbove and CriticalAbove are exclusive thresholds: a value
	// greater than the threshold is a finding. At least one is set.
	WarningAbove  *float64 `json:"warningAbove,omitempty"`
	CriticalAbove *float64 `json:"criticalAbove,omitempty"`
}

// NodeRiskWebhook configures the optional outgoing notification that an
// operator sends for a node at the critical level. The plugin never sends
// it on its own.
type NodeRiskWebhook struct {
	Enabled bool `json:"enabled"`
	// URL is the only target of the notification. It is https, or http to
	// a loopback address.
	URL string `json:"url"`
	// MinIntervalSeconds is the shortest time between two notifications
	// for the same node.
	MinIntervalSeconds int `json:"minIntervalSeconds,omitempty"`
	// AllowEditors lets users with the Editor role send the notification.
	// Without it only the Admin role can. Viewers never can.
	AllowEditors bool `json:"allowEditors,omitempty"`

	// Token comes from secureJsonData (NodeRiskWebhookTokenKey); it is
	// sent as a bearer token.
	Token string `json:"-"`
}

// NodeRiskPrometheusPasswordKey is the secureJsonData key of the password
// (or bearer token) of a cluster's node risk Prometheus API. The key is
// derived from the cluster ID and not configurable, so the block cannot
// name another secret (such as a database password) to send it elsewhere.
func NodeRiskPrometheusPasswordKey(clusterID string) string {
	return "nodeRiskPrometheusPassword." + clusterID
}

// NodeRiskWebhookTokenKey is the secureJsonData key of the bearer token of
// a cluster's node risk webhook. See NodeRiskPrometheusPasswordKey.
func NodeRiskWebhookTokenKey(clusterID string) string {
	return "nodeRiskWebhookToken." + clusterID
}

// Active reports whether the node risk evaluation is on for the cluster.
func (c *NodeRiskConfig) Active() bool {
	return c != nil && c.Enabled
}

// WebhookActive reports whether an operator can send the notification.
func (c *NodeRiskConfig) WebhookActive() bool {
	return c.Active() && c.Webhook != nil && c.Webhook.Enabled
}

// EffectiveSignals returns the configured signals, or the defaults when
// none are configured.
func (c *NodeRiskConfig) EffectiveSignals() []NodeRiskSignal {
	if c == nil || len(c.Signals) == 0 {
		return DefaultNodeRiskSignals()
	}
	return c.Signals
}

// defaults fills the unset values of an enabled block. A disabled block is
// left as stored.
func (c *NodeRiskConfig) defaults() {
	if !c.Active() {
		return
	}
	if c.LookbackMinutes == 0 {
		c.LookbackMinutes = NodeRiskDefaultLookbackMinutes
	}
	if c.HistoryDays == 0 {
		c.HistoryDays = NodeRiskDefaultHistoryDays
	}
	if len(c.Signals) == 0 {
		c.Signals = DefaultNodeRiskSignals()
	}
	if c.Webhook != nil && c.Webhook.Enabled && c.Webhook.MinIntervalSeconds == 0 {
		c.Webhook.MinIntervalSeconds = NodeRiskDefaultWebhookIntervalSeconds
	}
}

func above(threshold float64) *float64 { return &threshold }

// DefaultNodeRiskSignals returns the signals used when a cluster configures
// none. docs/node-health.md lists them with the exporter version each
// metric name was checked against. A metric that an exporter renamed
// appears under both names, joined with "or", so one default covers both
// generations; a name that the site does not export yields no data, which
// the evaluation reports as unknown, never as healthy.
func DefaultNodeRiskSignals() []NodeRiskSignal {
	return []NodeRiskSignal{
		{
			ID:           "gpu_xid",
			Name:         "GPU Xid error (last code)",
			Expr:         `max_over_time(DCGM_FI_DEV_XID_ERRORS{${filter}}[${window}]) or max_over_time(DCGM_FI_DEV_XID_ERROR{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
		{
			ID:            "gpu_row_remap_failure",
			Name:          "GPU row remapping failed",
			Expr:          `max_over_time(DCGM_FI_DEV_ROW_REMAP_FAILURE{${filter}}[${window}]) or max_over_time(DCGM_FI_DEV_ROW_REMAP_FAILED{${filter}}[${window}])`,
			CriticalAbove: above(0),
		},
		{
			ID:           "gpu_row_remap_uncorrectable",
			Name:         "GPU rows remapped after uncorrectable errors",
			Expr:         `increase(DCGM_FI_DEV_UNCORRECTABLE_REMAPPED_ROWS{${filter}}[${window}]) or increase(DCGM_FI_DEV_ROW_REMAP_UNCORRECTABLE_TOTAL{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
		{
			ID:            "gpu_ecc_dbe",
			Name:          "GPU double-bit ECC errors (volatile)",
			Expr:          `increase(DCGM_FI_DEV_ECC_DBE_VOL_TOTAL{${filter}}[${window}])`,
			CriticalAbove: above(0),
		},
		{
			ID:           "gpu_ecc_sbe",
			Name:         "GPU single-bit ECC errors (volatile)",
			Expr:         `increase(DCGM_FI_DEV_ECC_SBE_VOL_TOTAL{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
		{
			ID:           "gpu_thermal_throttle",
			Name:         "GPU thermal throttling",
			Expr:         `increase(DCGM_FI_DEV_THERMAL_VIOLATION{${filter}}[${window}]) or increase(DCGM_FI_DEV_GPU_THERMAL_THROTTLE_SECONDS_TOTAL{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
		{
			ID:           "cpu_thermal_throttle",
			Name:         "CPU package thermal throttling",
			Expr:         `increase(node_cpu_package_throttles_total{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
		{
			ID:           "nvlink_crc_flit",
			Name:         "NVLink flow-control CRC errors",
			Expr:         `increase(DCGM_FI_DEV_NVLINK_CRC_FLIT_ERROR_COUNT_TOTAL{${filter}}[${window}]) or increase(DCGM_FI_DEV_NVLINK_CRC_FLIT_ERROR_TOTAL{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
		{
			ID:           "nvlink_crc_data",
			Name:         "NVLink data CRC errors",
			Expr:         `increase(DCGM_FI_DEV_NVLINK_CRC_DATA_ERROR_COUNT_TOTAL{${filter}}[${window}]) or increase(DCGM_FI_DEV_NVLINK_CRC_DATA_ERROR_TOTAL{${filter}}[${window}]) or increase(DCGM_FI_DEV_NVLINK_CRC_ERROR_TOTAL{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
		{
			ID:           "rdma_link_down",
			Name:         "InfiniBand link downed",
			Expr:         `increase(node_infiniband_link_downed_total{${filter}}[${window}])`,
			WarningAbove: above(0),
		},
	}
}

var (
	nodeRiskSignalIDPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	nodeRiskPlaceholderPattern = regexp.MustCompile(`\$\{[^}]*\}`)
)

// Validate checks an enabled block. A nil or disabled block is valid: its
// values are not used.
func (c *NodeRiskConfig) Validate() error {
	if !c.Active() {
		return nil
	}
	if err := validateNodeRiskPrometheus(c.PrometheusURL, c.PrometheusUser); err != nil {
		return err
	}
	if c.LookbackMinutes < 1 || c.LookbackMinutes > NodeRiskMaxLookbackMinutes {
		return fmt.Errorf("nodeRisk lookbackMinutes must be between 1 and %d", NodeRiskMaxLookbackMinutes)
	}
	if c.HistoryDays < 1 || c.HistoryDays > NodeRiskMaxHistoryDays {
		return fmt.Errorf("nodeRisk historyDays must be between 1 and %d", NodeRiskMaxHistoryDays)
	}
	if err := validateNodeRiskSignals(c.Signals); err != nil {
		return err
	}
	return c.Webhook.validate()
}

func validateNodeRiskPrometheus(rawURL, user string) error {
	if strings.TrimSpace(rawURL) == "" {
		return fmt.Errorf("nodeRisk prometheusUrl is required when nodeRisk is enabled")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("nodeRisk prometheusUrl must be an absolute http or https URL")
	}
	if parsed.User != nil {
		return fmt.Errorf("nodeRisk prometheusUrl must not contain credentials; use prometheusUser and the stored password")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return fmt.Errorf("nodeRisk prometheusUrl must not contain a query or a fragment")
	}
	if len(user) > 128 || strings.ContainsRune(user, ':') || hasControlRune(user) {
		return fmt.Errorf("nodeRisk prometheusUser must be at most 128 characters without ':' or control characters")
	}
	return nil
}

func validateNodeRiskSignals(signals []NodeRiskSignal) error {
	if len(signals) == 0 {
		return fmt.Errorf("nodeRisk needs at least one signal")
	}
	if len(signals) > NodeRiskMaxSignals {
		return fmt.Errorf("nodeRisk accepts at most %d signals", NodeRiskMaxSignals)
	}
	seen := make(map[string]struct{}, len(signals))
	for _, signal := range signals {
		if !nodeRiskSignalIDPattern.MatchString(signal.ID) {
			return fmt.Errorf("nodeRisk signal id %q must match %s", signal.ID, nodeRiskSignalIDPattern)
		}
		if _, dup := seen[signal.ID]; dup {
			return fmt.Errorf("nodeRisk signal id %q is used twice", signal.ID)
		}
		seen[signal.ID] = struct{}{}
		if err := signal.validate(); err != nil {
			return fmt.Errorf("nodeRisk signal %s: %w", signal.ID, err)
		}
	}
	return nil
}

func (s NodeRiskSignal) validate() error {
	if strings.TrimSpace(s.Name) == "" || len(s.Name) > NodeRiskMaxNameBytes || hasControlRune(s.Name) {
		return fmt.Errorf("name must be 1 to %d bytes without control characters", NodeRiskMaxNameBytes)
	}
	if strings.TrimSpace(s.Expr) == "" || len(s.Expr) > NodeRiskMaxExprBytes {
		return fmt.Errorf("expr must be 1 to %d bytes", NodeRiskMaxExprBytes)
	}
	for _, r := range s.Expr {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return fmt.Errorf("expr must not contain control characters")
		}
	}
	for _, placeholder := range nodeRiskPlaceholderPattern.FindAllString(s.Expr, -1) {
		if placeholder != NodeRiskFilterPlaceholder && placeholder != NodeRiskWindowPlaceholder {
			return fmt.Errorf("expr uses the unknown placeholder %s; the placeholders are %s and %s",
				placeholder, NodeRiskFilterPlaceholder, NodeRiskWindowPlaceholder)
		}
	}
	if s.WarningAbove == nil && s.CriticalAbove == nil {
		return fmt.Errorf("needs warningAbove, criticalAbove or both")
	}
	for _, threshold := range []*float64{s.WarningAbove, s.CriticalAbove} {
		if threshold != nil && (math.IsNaN(*threshold) || math.IsInf(*threshold, 0)) {
			return fmt.Errorf("thresholds must be finite numbers")
		}
	}
	if s.WarningAbove != nil && s.CriticalAbove != nil && *s.CriticalAbove < *s.WarningAbove {
		return fmt.Errorf("criticalAbove must not be below warningAbove")
	}
	return nil
}

func (w *NodeRiskWebhook) validate() error {
	if w == nil || !w.Enabled {
		return nil
	}
	if err := ValidateNodeRiskWebhookURL(w.URL); err != nil {
		return err
	}
	if w.MinIntervalSeconds < NodeRiskMinWebhookIntervalSeconds || w.MinIntervalSeconds > NodeRiskMaxWebhookIntervalSeconds {
		return fmt.Errorf("nodeRisk webhook minIntervalSeconds must be between %d and %d",
			NodeRiskMinWebhookIntervalSeconds, NodeRiskMaxWebhookIntervalSeconds)
	}
	return nil
}

// ValidateNodeRiskWebhookURL accepts the only URL shapes a webhook may
// have: https to any host, or http to a loopback address. Plain http to
// another host would send the payload and the bearer token in clear text
// to whatever answers at that address. Credentials, a query and a fragment
// are rejected: a secret in the URL would be stored in jsonData, where
// every administrator can read it.
func ValidateNodeRiskWebhookURL(rawURL string) error {
	if strings.TrimSpace(rawURL) == "" {
		return fmt.Errorf("nodeRisk webhook url is required when the webhook is enabled")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return fmt.Errorf("nodeRisk webhook url must be an absolute https URL")
	}
	if parsed.User != nil {
		return fmt.Errorf("nodeRisk webhook url must not contain credentials; store the token as a secret")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return fmt.Errorf("nodeRisk webhook url must not contain a query or a fragment; store the token as a secret")
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		if IsLoopbackHost(parsed.Hostname()) {
			return nil
		}
		return fmt.Errorf("nodeRisk webhook url must use https; http is accepted only for a loopback address")
	default:
		return fmt.Errorf("nodeRisk webhook url must be an absolute https URL")
	}
}

// IsLoopbackHost reports whether host is "localhost" or a loopback IP
// literal. A name that only resolves to a loopback address does not count:
// the sender checks the address it connects to as well.
func IsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func hasControlRune(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

// resolveNodeRiskSecrets copies the secrets of every cluster's node risk
// block from the decrypted secureJsonData.
func (s *Settings) resolveNodeRiskSecrets(secure map[string]string) {
	for idx := range s.Clusters {
		config := s.Clusters[idx].NodeRisk
		if config == nil {
			continue
		}
		config.PrometheusPassword = secure[NodeRiskPrometheusPasswordKey(s.Clusters[idx].ID)]
		if config.Webhook != nil {
			config.Webhook.Token = secure[NodeRiskWebhookTokenKey(s.Clusters[idx].ID)]
		}
	}
}

// validateNodeRisk checks the node risk block of every cluster.
func validateNodeRisk(clusters []ClusterProfile) error {
	for _, cluster := range clusters {
		if err := cluster.NodeRisk.Validate(); err != nil {
			return fmt.Errorf("cluster %s: %w", cluster.ID, err)
		}
	}
	return nil
}
