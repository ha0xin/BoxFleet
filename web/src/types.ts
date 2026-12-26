export type AdminNodeStatus = "pending" | "active" | "disabled" | "degraded";
export type AdminNodeApplyStatus = "pending" | "applied" | "failed" | "rolled_back";

export type AdminNodeHost = {
  id: string;
  host: string;
  tag: string;
  selected: boolean;
};

export type NodeTrafficBillingMode = "bidirectional" | "outbound" | "inbound" | "max";
export type NodeTrafficSource = "auto" | "nic" | "sing_box";

export type NodeTrafficQuota = {
  quota_bytes: number;
  reset_at?: string;
  billing_mode: NodeTrafficBillingMode;
  traffic_source: NodeTrafficSource;
  calibrated_used_bytes?: number;
  clear_calibration?: boolean;
};

export type NodeTrafficProviderStatus = {
  provider: "kiwivm" | string;
  veid?: string;
  has_api_key: boolean;
  last_synced_at?: string;
  last_error?: string;
  quota_bytes?: number;
  used_bytes?: number;
  reset_at?: string;
  plan?: string;
  node_datacenter?: string;
  node_location?: string;
  data_multiplier?: number;
  suspended?: boolean;
};

export type NodeTrafficCycle = NodeTrafficQuota & {
  effective_source: "nic" | "sing_box" | "hybrid" | "provider" | "none";
  cycle_start: string;
  cycle_end: string;
  used_bytes: number;
  calibration_offset_bytes?: number;
  rx_bytes: number;
  tx_bytes: number;
  projected_bytes: number;
  percent: number;
  elapsed_fraction: number;
};

export type NodeHostSpecs = {
  cpu_model?: string;
  cpu_cores?: number;
  mem_total_bytes?: number;
  swap_total_bytes?: number;
  disk_total_bytes?: number;
  platform?: string;
  kernel_version?: string;
  arch?: string;
  virtualization?: string;
  tcp_congestion?: string;
};

export type NodeLiveMetrics = {
  node_name?: string;
  observed_at: string;
  cpu_percent: number;
  mem_used_bytes: number;
  mem_total_bytes: number;
  swap_used_bytes: number;
  swap_total_bytes: number;
  disk_used_bytes: number;
  disk_total_bytes: number;
  load1: number;
  load5: number;
  load15: number;
  uptime_seconds: number;
  net_rx_bytes_per_sec: number;
  net_tx_bytes_per_sec: number;
  tcp_connections: number;
  udp_connections: number;
  sing_box_rss_bytes: number;
  sing_box_fds: number;
  sing_box_fd_limit: number;
};

export type NodeMetricsPoint = {
  bucket_start: string;
  cpu_percent: number;
  mem_used_bytes: number;
  mem_total_bytes: number;
  disk_used_bytes: number;
  disk_total_bytes: number;
  load1: number;
  net_rx_bytes_per_sec: number;
  net_tx_bytes_per_sec: number;
  tcp_connections: number;
  udp_connections: number;
  sing_box_rss_bytes: number;
  sing_box_fds: number;
};

export type NodeMetricsSeriesResponse = {
  range: "1h" | "6h" | "24h" | "7d";
  bucket_seconds: number;
  points: NodeMetricsPoint[];
};

export type NATType =
  | "open_internet"
  | "symmetric_firewall"
  | "full_cone"
  | "restricted_cone"
  | "port_restricted_cone"
  | "cone_nat"
  | "symmetric"
  | "nat"
  | "udp_blocked"
  | "unavailable";

export type NATFamilyProbe = {
  available: boolean;
  direct?: boolean;
  nat_type: NATType;
  mapping?: string;
  filtering?: string;
  public_ip?: string;
  public_port?: number;
  stun_server?: string;
  error?: string;
};

export type NodeNATProfile = {
  probed_at: string;
  ipv4?: NATFamilyProbe;
  ipv6?: NATFamilyProbe;
};

export type AdminNode = {
  network?: NodeNetworkSummary;
  traffic_cycle?: NodeTrafficCycle;
  traffic_provider?: NodeTrafficProviderStatus;
  host_specs?: NodeHostSpecs;
  live_metrics?: NodeLiveMetrics;
  nat_profile?: NodeNATProfile;
  id: string;
  name: string;
  public_host: string;
  country_code?: string;
  hosts?: AdminNodeHost[];
  status: AdminNodeStatus;
  sing_box_version: string;
  last_seen_at: string;
  target_version?: string;
  current_version?: string;
  apply_status?: AdminNodeApplyStatus;
  apply_error?: string;
  latest_heartbeat?: string;
  agent_version?: string;
  agent_goos?: string;
  agent_goarch?: string;
  capabilities?: string[];
  active_operation?: NodeOperation;
  has_active_token?: boolean;
  deleted_at: string;
};

export type NodeObservedIP = {
  address: string;
  family: number;
  source: "direct" | "cloudflare";
  observed_at: string;
  stale: boolean;
};

export type NodeNetworkSummary = {
  revision: number;
  address_count: number;
  collected_at: string;
  received_at: string;
  attempted_at: string;
  error: string;
  stale: boolean;
  observed_ips: NodeObservedIP[];
};

export type NodeAddress = {
  address: string;
  family: number;
  prefix_length: number;
  interface: string;
  interface_index: number;
  interface_up: boolean;
  scope: string;
  flags_known: boolean;
  temporary: boolean;
  deprecated: boolean;
  tentative: boolean;
  dad_failed: boolean;
};

export type NodeNetwork = NodeNetworkSummary & { addresses: NodeAddress[] };

export type NodeOperationStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled" | "expired";

export type NodeOperation = {
  id: string;
  node_id: string;
  kind: string;
  status: NodeOperationStatus;
  phase: string;
  payload: Record<string, unknown>;
  result: Record<string, unknown>;
  idempotency_key: string;
  required_capabilities: string[];
  attempt: number;
  lease_expires_at?: string;
  cancel_requested: boolean;
  requested_at: string;
  started_at?: string;
  finished_at?: string;
  updated_at: string;
  error?: string;
};

export type NodeOperationEvent = {
  id: string;
  operation_id: string;
  attempt: number;
  sequence: number;
  status: NodeOperationStatus;
  phase: string;
  message?: string;
  details: Record<string, unknown>;
  result: Record<string, unknown>;
  error?: string;
  reported_at: string;
};

export type NodeOperationDetail = {
  operation: NodeOperation;
  events: NodeOperationEvent[];
};

export type AdminRelease = {
  repo: string;
  boxfleet_version: string;
  agent_version: string;
  sing_box_version: string;
  updates_enabled: boolean;
  update_error?: string;
};

export type NodeUpdateCampaignMember = {
  campaign_id: string;
  node_id: string;
  node_name: string;
  position: number;
  batch_number: number;
  kind: string;
  operation_id?: string;
  status: string;
  error?: string;
  started_at?: string;
  finished_at?: string;
  updated_at: string;
};

export type NodeUpdateCampaign = {
  id: string;
  release: string;
  components: string[];
  status: "queued" | "running" | "paused" | "succeeded" | "cancelled";
  idempotency_key: string;
  batch_size: number;
  current_batch: number;
  requested_at: string;
  started_at?: string;
  finished_at?: string;
  updated_at: string;
  error?: string;
};

export type NodeUpdateCampaignDetail = {
  campaign: NodeUpdateCampaign;
  members: NodeUpdateCampaignMember[];
};

export type ConfigChange = {
  node: string;
  target_hash: string;
  rendered_hash: string;
  target_version: string;
  target_config: string;
  rendered_config: string;
};

export type ConfigChangesResponse = { changed: ConfigChange[] };

export type PublishResult = {
  node: string;
  id?: string;
  version: number | string;
  hash?: string;
  created?: boolean;
};

export type PublishResponse = { published: PublishResult[] };

export type AdminNodeBootstrap = {
  node: AdminNode;
  bootstrap_string: string;
  install_script_url: string;
};

export type AdminNodesResponse = {
  nodes: AdminNode[];
  total: number;
  limit: number;
  offset: number;
};

export type AdminProxy = {
  id: string;
  node_name: string;
  name: string;
  protocol: string;
  listen: string;
  listen_port: number;
  transport: string;
  enabled: boolean;
  traffic_multiplier: number;
  direct_publish: boolean;
  short_id: string;
  settings_json: string;
  inbound_rules_json: string;
  outbound_rules_json: string;
  route_rules_json: string;
  created_at: string;
  updated_at: string;
  deleted_at: string;
};

export type AdminProxiesResponse = {
  proxies: AdminProxy[];
  total: number;
  limit: number;
  offset: number;
};

export type AdminPath = {
  id: string;
  name: string;
  display_name: string;
  endpoint_id: string;
  proxy_id: string;
  proxy_name: string;
  node_name: string;
  host_id: string;
  host: string;
  host_tag: string;
  dialer_path_id: string;
  enabled: boolean;
  visibility: "selectable" | "dependency";
  managed: boolean;
  sort_order: number;
  created_at: string;
  updated_at: string;
};

export type AdminPathAccess = {
	direct_grant?: boolean;
	groups?: Array<{id: string; name: string}>;
  id: string;
  path_id: string;
  proxy_user_id: string;
  enabled: boolean;
  deleted_at: string;
  created_at: string;
  updated_at: string;
};

export type AdminUser = {
  id: string;
  name: string;
  display_name: string;
  status: string;
  global_quota_bytes: number;
  expire_at: string;
  // Legacy field name: this is the number of active product-level Path grants.
  proxy_count: number;
  deleted_at: string;
};

// The status the server derives, filters, and sorts on. It differs from
// AdminUser["status"]: quota exhaustion and expiry are states the stored column
// only learns about later, so the derived value is what a row must badge.
export type AdminUserEffectiveStatus = "active" | "disabled" | "expired" | "quota_exceeded" | "deleted";

// One row of the paged inventory: every AdminUser field, plus the derived status
// and the traffic totals the server resolved in the same query. Traffic arrives
// with the page precisely so a paged table never needs the full
// /api/admin/traffic/users inventory alongside it.
export type AdminUserRow = AdminUser & {
  effective_status: AdminUserEffectiveStatus;
  traffic: TrafficVolume;
};

export type AdminUsersResponse = {
  users: AdminUserRow[];
  total: number;
  limit: number;
  offset: number;
};

export type UserConnectionInfo = {
  user: string;
  nodes: Array<{
    user: string;
    node: string;
    proxies: Array<{
      name: string;
      proxy_name: string;
      host_tag: string;
      type: string;
      server: string;
      server_port: number;
      uuid: string;
      flow: string;
      server_name: string;
      public_key: string;
      short_id: string;
      // Shadowsocks 2022 only; omitted by the server for VLESS-Reality.
      cipher?: string;
      password?: string;
      // Set when the Path is chained through another Path.
      dialer_proxy?: string;
    }>;
  }>;
};

export type MihomoRewrite = {
  id: string;
  template_id?: string;
  name: string;
  kind: "yaml" | "javascript";
  content: string;
  enabled: boolean;
};

export type MihomoProfileDocument = { rewrites: MihomoRewrite[] };

export type MihomoProfile = {
  id: string;
  name: string;
  description: string;
  proxy_user_id: string;
  proxy_user_name: string;
  document: MihomoProfileDocument;
  created_at: string;
  updated_at: string;
};

export type MihomoRewriteTemplate = {
  id: string;
  name: string;
  description: string;
  kind: "yaml" | "javascript";
  content: string;
  built_in: boolean;
  created_at: string;
  updated_at: string;
};

export type MihomoProfileSubscription = {
  active: boolean;
  url: string;
  created_at: string;
  last_used_at: string;
};

export type MihomoDiagnostic = {
  severity: "error" | "warning";
  code: string;
  path?: string;
  message: string;
};

export type MihomoLogEntry = { level: string; message: string };

export type MihomoPreview = {
  yaml: string;
  logs: MihomoLogEntry[];
  diagnostics: MihomoDiagnostic[];
};

export type TrafficRow = {
  user_name: string;
  direction: string;
  raw_bytes: number;
  billable_bytes: number;
};

export type NetworkEvent = {
  event_time?: string;
  id?: string;
  source?: "journal" | "stream";
  connection_id?: string | null;
  started_at?: string | null;
  domain?: string | null;
  network?: string | null;
  ip_version?: number | null;
  protocol?: string | null;
  inbound?: string | null;
  inbound_type?: string | null;
  rule?: string | null;
  outbound?: string | null;
  outbound_type?: string | null;
  chain?: string | null;
  uplink_bytes?: number | null;
  downlink_bytes?: number | null;
  duration_ms?: number | null;
  connections_closed?: number | null;
  node_name: string;
  user_name: string;
  auth_name: string;
  source_ip: string;
  target_host: string;
  target_port: number;
  action: string;
  raw_message: string;
  count: number;
  window_start: string;
  window_end: string;
  created_at: string;
};

export type NetworkEventsResponse = {
  events: NetworkEvent[];
  total: number;
  limit: number;
  offset: number;
};

// Bucketed telemetry. The server owns bucket derivation and zero-fill; the
// client renders `points` as delivered and never re-buckets. Hour buckets are
// UTC; day buckets honour the `offset_minutes` the client sends.
export type SeriesBucket = "1m" | "5m" | "hour" | "day";

export type TrafficSeriesGroup = "total" | "user" | "node";

export type TrafficVolume = {
  uplink_raw_bytes: number;
  uplink_billable_bytes: number;
  downlink_raw_bytes: number;
  downlink_billable_bytes: number;
};

export type TrafficPoint = TrafficVolume & { bucket_start: string };

export type TrafficSeries = {
  key: string;
  label: string;
  points: TrafficPoint[];
  totals: TrafficVolume;
};

export type TrafficSeriesResponse = {
  bucket: SeriesBucket;
  offset_minutes: number;
  start: string;
  end: string;
  group: TrafficSeriesGroup;
  series: TrafficSeries[];
  truncated: boolean;
};

export type NetworkEventSeriesGroup = "total" | "action" | "node" | "user";

export type NetworkEventPoint = {
  bucket_start: string;
  count: number;
};

export type NetworkEventSeries = {
  key: string;
  label: string;
  points: NetworkEventPoint[];
  total: number;
};

export type NetworkEventActionCount = {
  action: string;
  count: number;
};

export type NetworkEventSeriesResponse = {
  bucket: SeriesBucket;
  offset_minutes: number;
  start: string;
  end: string;
  group: NetworkEventSeriesGroup;
  series: NetworkEventSeries[];
  actions: NetworkEventActionCount[];
  truncated: boolean;
};

export type ServiceUsageGroup = "service" | "category";

// Connections per service — log events carry no byte counts, so this is never
// traffic. Label it "connections" wherever it is rendered.
export type ServiceUsageRow = {
  key: string;
  label: string;
  category: string;
  connections: number;
  hosts: number;
};

export type ServiceUsageResponse = {
  start: string;
  end: string;
  group: ServiceUsageGroup;
  rows: ServiceUsageRow[];
  other: ServiceUsageRow;
  total_connections: number;
  total_hosts: number;
  truncated: boolean;
  catalog_version: string;
};

export type ServiceCatalogItem = {
  key: string;
  label: string;
  category: string;
};

export type ServiceCatalogResponse = {
  catalog_version: string;
  services: ServiceCatalogItem[];
  categories: string[];
};

export type ServiceClassificationSource = "override" | "catalog" | "publicsuffix" | "ip" | "invalid" | "unknown";

export type NetworkEventHost = {
  host: string;
  service: string;
  service_label: string;
  category: string;
  source: ServiceClassificationSource;
  connections: number;
  last_seen: string;
};

export type NetworkEventHostsResponse = {
  hosts: NetworkEventHost[];
  total: number;
  limit: number;
  offset: number;
  truncated: boolean;
};

export type ActiveConnection = {
  connection_id: string;
  node_name: string;
  user_name: string;
  auth_name: string;
  source_ip: string;
  target_host: string;
  target_port: number;
  domain: string;
  service: string;
  service_label: string;
  service_category: string;
  network: string;
  ip_version: number;
  protocol: string;
  inbound: string;
  inbound_type: string;
  rule: string;
  outbound: string;
  outbound_type: string;
  chain: string;
  uplink_bytes: number;
  downlink_bytes: number;
  duration_ms: number;
  started_at: string;
  last_seen_at: string;
};

export type ActiveConnectionsResponse = {
  connections: ActiveConnection[];
  total: number;
  total_uplink_bytes: number;
  total_downlink_bytes: number;
  updated_at: string;
};

export type Overview = {
  nodes: AdminNode[];
  users: AdminUser[];
  traffic: TrafficRow[];
  release: {
    repo: string;
    boxfleet_version: string;
    agent_version: string;
    sing_box_version: string;
    updates_enabled?: boolean;
    update_error?: string;
  };
};

export type Page =
  | "overview"
  | "nodes"
  | "proxies"
  | "paths"
  | "users"
  | "mihomo-profiles"
  | "traffic"
  | "network-events"
  | "settings";

export type DeletionResourceKind = "node" | "proxy" | "user" | "path";
export type DeletionImpactItem = { kind: string; id: string; name: string; effect: string };
export type DeletionImpact = { items: DeletionImpactItem[]; blocked?: string };
