package protocol

// ---------- NexusWork HTTP Plugin Protocol v1 完整强类型契约 ----------

type ConfigFieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type ConfigFieldSpec struct {
	Key          string              `json:"key"`
	Label        string              `json:"label"`
	Type         string              `json:"type"`
	Required     bool                `json:"required,omitempty"`
	Secret       bool                `json:"secret,omitempty"`
	Advanced     bool                `json:"advanced,omitempty"`
	DefaultValue string              `json:"defaultValue,omitempty"`
	Placeholder  string              `json:"placeholder,omitempty"`
	HelpText     string              `json:"helpText,omitempty"`
	Options      []ConfigFieldOption `json:"options,omitempty"`
}

type GuardCheckSpec struct {
	CapabilityKey string `json:"capabilityKey"`
	DisplayName   string `json:"displayName"`
	Description   string `json:"description"`
}

type ActionParamSpec struct {
	Key          string              `json:"key"`
	Label        string              `json:"label"`
	Type         string              `json:"type"`
	Required     bool                `json:"required,omitempty"`
	DefaultValue string              `json:"defaultValue,omitempty"`
	Placeholder  string              `json:"placeholder,omitempty"`
	HelpText     string              `json:"helpText,omitempty"`
	Options      []ConfigFieldOption `json:"options,omitempty"`
}

type ActionSpec struct {
	ActionKey           string            `json:"actionKey"`
	DisplayName         string            `json:"displayName"`
	Description         string            `json:"description"`
	Danger              bool              `json:"danger,omitempty"`
	AllowAgentConfigKey string            `json:"allowAgentConfigKey,omitempty"`
	Params              []ActionParamSpec `json:"params,omitempty"`
}

type MCPToolSpec struct {
	Name                string         `json:"name"`
	Description         string         `json:"description"`
	InputSchema         map[string]any `json:"inputSchema,omitempty"`
	EntityScoped        bool           `json:"entityScoped,omitempty"`
	ReadOnly            bool           `json:"readOnly,omitempty"`
	Danger              bool           `json:"danger,omitempty"`
	AllowAgentConfigKey string         `json:"allowAgentConfigKey,omitempty"`
}

type WorkspacePageSpec struct {
	PageKey     string `json:"pageKey"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Order       int    `json:"order,omitempty"`
}

type ScheduledJobSpec struct {
	JobKey          string `json:"jobKey"`
	DisplayName     string `json:"displayName"`
	Description     string `json:"description,omitempty"`
	IntervalSeconds int    `json:"intervalSeconds"`
}

type RuntimeSpec struct {
	Type        string            `json:"type"`
	Image       string            `json:"image,omitempty"`
	Port        int               `json:"port,omitempty"`
	HealthPath  string            `json:"healthPath,omitempty"`
	CPULimit    string            `json:"cpuLimit,omitempty"`
	MemoryLimit string            `json:"memoryLimit,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
}

type Manifest struct {
	Key                   string              `json:"key"`
	DisplayName           string              `json:"displayName"`
	Category              string              `json:"category"`
	CategoryLabel         string              `json:"categoryLabel"`
	Description           string              `json:"description"`
	Author                string              `json:"author"`
	Version               string              `json:"version"`
	HomepageURL           string              `json:"homepageUrl,omitempty"`
	EndpointURL           string              `json:"endpointUrl"`
	Runtime               *RuntimeSpec        `json:"runtime,omitempty"`
	Tags                  []string            `json:"tags,omitempty"`
	ReadmeMarkdown        string              `json:"readmeMarkdown,omitempty"`
	Traits                []string            `json:"traits"`
	SupportsMultiInstance bool                `json:"supportsMultiInstance"`
	ConfigSchema          []ConfigFieldSpec   `json:"configSchema"`
	GuardChecks           []GuardCheckSpec    `json:"guardChecks,omitempty"`
	Actions               []ActionSpec        `json:"actions,omitempty"`
	MCPTools              []MCPToolSpec       `json:"mcpTools,omitempty"`
	Pages                 []WorkspacePageSpec `json:"pages,omitempty"`
	ScheduledJobs         []ScheduledJobSpec  `json:"scheduledJobs,omitempty"`
}

// ---------- 入站请求载荷 ----------

type ExternalLinkSnapshot struct {
	LinkID           string            `json:"linkId,omitempty"`
	PluginInstanceID string            `json:"pluginInstanceId,omitempty"`
	PluginKey        string            `json:"pluginKey"`
	ResourceType     string            `json:"resourceType"`
	ExternalID       string            `json:"externalId"`
	Title            string            `json:"title"`
	URL              string            `json:"url,omitempty"`
	Status           string            `json:"status,omitempty"`
	Metadata         map[string]string `json:"metadata,omitempty"`
	Meta             map[string]any    `json:"meta,omitempty"`
	InheritedFrom    string            `json:"inheritedFrom,omitempty"`
}

type EntityContext struct {
	WorkspaceSlug  string                 `json:"workspaceSlug"`
	EntityID       string                 `json:"entityId"`
	EntityCode     string                 `json:"entityCode"`
	TypeKey        string                 `json:"typeKey"`
	TypeName       string                 `json:"typeName"`
	Title          string                 `json:"title"`
	CurrentNodeID  string                 `json:"currentNodeId"`
	Attributes     map[string]string      `json:"attributes"`
	Links          []ExternalLinkSnapshot `json:"links"`
	DirectLinks    []ExternalLinkSnapshot `json:"DirectLinks"`
	InheritedLinks []ExternalLinkSnapshot `json:"InheritedLinks"`
}

type HealthRequest struct {
	PluginKey string            `json:"pluginKey"`
	Workspace string            `json:"workspace"`
	Instance  string            `json:"instance"`
	Config    map[string]string `json:"config"`
}

type ResourcesRequest struct {
	PluginKey    string            `json:"pluginKey"`
	Workspace    string            `json:"workspace"`
	ResourceType string            `json:"resourceType"`
	Query        string            `json:"query"`
	Config       map[string]string `json:"config"`
}

type PanelRequest struct {
	PluginKey string            `json:"pluginKey"`
	Workspace string            `json:"workspace"`
	Entity    EntityContext     `json:"entity"`
	Config    map[string]string `json:"config"`
}

type ActionRequest struct {
	PluginKey string            `json:"pluginKey"`
	Workspace string            `json:"workspace"`
	Entity    EntityContext     `json:"entity"`
	ActionKey string            `json:"actionKey"`
	Params    map[string]string `json:"params"`
	Config    map[string]string `json:"config"`
}

type GuardRequest struct {
	PluginKey     string            `json:"pluginKey"`
	Workspace     string            `json:"workspace"`
	Entity        EntityContext     `json:"entity"`
	CapabilityKey string            `json:"capabilityKey"`
	Params        map[string]string `json:"params"`
	Config        map[string]string `json:"config"`
}

type PromptContextRequest struct {
	PluginKey string            `json:"pluginKey"`
	Workspace string            `json:"workspace"`
	Entity    EntityContext     `json:"entity"`
	Config    map[string]string `json:"config"`
}

type MCPToolRequest struct {
	PluginKey string            `json:"pluginKey"`
	Workspace string            `json:"workspace"`
	Entity    *EntityContext    `json:"entity,omitempty"`
	ToolName  string            `json:"toolName"`
	Arguments map[string]any    `json:"arguments"`
	Config    map[string]string `json:"config"`
}

type WorkspacePageRequest struct {
	PluginKey string            `json:"pluginKey"`
	Workspace string            `json:"workspace"`
	Instance  string            `json:"instance"`
	PageKey   string            `json:"pageKey"`
	Query     map[string]string `json:"query"`
	Config    map[string]string `json:"config"`
}

type ScheduledJobRequest struct {
	PluginKey string            `json:"pluginKey"`
	Workspace string            `json:"workspace"`
	Instance  string            `json:"instance"`
	JobKey    string            `json:"jobKey"`
	Config    map[string]string `json:"config"`
}

// ---------- 出站响应载荷 ----------

type ResourceSearchItem struct {
	ResourceType string            `json:"resourceType"`
	ExternalID   string            `json:"externalId"`
	Title        string            `json:"title"`
	Subtitle     string            `json:"subtitle,omitempty"`
	URL          string            `json:"url,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

type PanelBadge struct {
	Label string `json:"label"`
	Tone  string `json:"tone"`
}

type PanelItem struct {
	Key         string      `json:"key"`
	Kind        string      `json:"kind"`
	Title       string      `json:"title"`
	Subtitle    string      `json:"subtitle,omitempty"`
	URL         string      `json:"url,omitempty"`
	StatusBadge *PanelBadge `json:"statusBadge,omitempty"`
	Meta        []string    `json:"meta,omitempty"`
}

type PanelMetricItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Hint  string `json:"hint,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

type PanelUIBlock struct {
	Type     string            `json:"type"` // markdown | metrics | table | callout
	Title    string            `json:"title,omitempty"`
	Tone     string            `json:"tone,omitempty"`
	Markdown string            `json:"markdown,omitempty"`
	Metrics  []PanelMetricItem `json:"metrics,omitempty"`
	Columns  []string          `json:"columns,omitempty"`
	Rows     [][]string        `json:"rows,omitempty"`
}

type PanelSection struct {
	Key      string         `json:"key"`
	Label    string         `json:"label"`
	Count    int            `json:"count,omitempty"`
	EmptyTip string         `json:"emptyTip,omitempty"`
	Items    []PanelItem    `json:"items"`
	Blocks   []PanelUIBlock `json:"blocks,omitempty"`
}

type PanelAction struct {
	ActionKey     string            `json:"actionKey"`
	Label         string            `json:"label"`
	Description   string            `json:"description,omitempty"`
	Tone          string            `json:"tone,omitempty"`
	ConfirmText   string            `json:"confirmText,omitempty"`
	DefaultParams map[string]string `json:"defaultParams,omitempty"`
	Params        []ActionParamSpec `json:"params,omitempty"`
}

type PanelResourceView struct {
	ResourceID    string               `json:"resourceId"`
	Title         string               `json:"title"`
	Subtitle      string               `json:"subtitle,omitempty"`
	BoundResource ExternalLinkSnapshot `json:"boundResource"`
	Sections      []PanelSection       `json:"sections,omitempty"`
	Items         []PanelItem          `json:"items"`
	Actions       []PanelAction        `json:"actions,omitempty"`
	Warning       string               `json:"warning,omitempty"`
}

type PanelCard struct {
	Headline                string                 `json:"headline"`
	Subtitle                string                 `json:"subtitle,omitempty"`
	BoundResource           *ExternalLinkSnapshot  `json:"boundResource,omitempty"`
	BoundResources          []ExternalLinkSnapshot `json:"boundResources,omitempty"`
	CanBindResource         bool                   `json:"canBindResource,omitempty"`
	BindResourceType        string                 `json:"bindResourceType,omitempty"`
	BindResourceCardinality string                 `json:"bindResourceCardinality,omitempty"`
	BindResourceHint        string                 `json:"bindResourceHint,omitempty"`
	ResourceViews           []PanelResourceView    `json:"resourceViews,omitempty"`
	Sections                []PanelSection         `json:"sections,omitempty"`
	Items                   []PanelItem            `json:"items"`
	Blocks                  []PanelUIBlock         `json:"blocks,omitempty"`
	Actions                 []PanelAction          `json:"actions,omitempty"`
	Warning                 string                 `json:"warning,omitempty"`
}

type WorkspacePageContent struct {
	Title    string         `json:"title"`
	Subtitle string         `json:"subtitle,omitempty"`
	Blocks   []PanelUIBlock `json:"blocks,omitempty"`
	Sections []PanelSection `json:"sections,omitempty"`
	Warning  string         `json:"warning,omitempty"`
}

type PromptContextSnippet struct {
	Title    string `json:"title"`
	Content  string `json:"content"`
	Priority int    `json:"priority,omitempty"`
}

type MCPToolResult struct {
	OK      bool           `json:"ok"`
	Text    string         `json:"text,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
	Error   string         `json:"error,omitempty"`
	IsError bool           `json:"isError,omitempty"`
}

type GuardCheckResult struct {
	Passed  bool   `json:"passed"`
	Message string `json:"message"`
}

type ActionResult struct {
	OK      bool           `json:"ok"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data,omitempty"`
}

type ScheduledJobRunResult struct {
	OK      bool   `json:"ok"`
	Summary string `json:"summary,omitempty"`
	Error   string `json:"error,omitempty"`
}
