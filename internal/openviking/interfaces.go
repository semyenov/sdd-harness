package openviking

import "context"

// Publisher определяет минимальный контракт OpenViking, требуемый control-plane.
type Publisher interface {
	Health(ctx context.Context) error
	PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error
}

// SemanticHit представляет один ранжированный ресурс, возвращенный семантическим поиском OpenViking.
type SemanticHit struct {
	URI      string  `json:"uri"`
	Score    float64 `json:"score"`
	Abstract string  `json:"abstract,omitempty"`
	Overview string  `json:"overview,omitempty"`
	Level    int     `json:"level,omitempty"`
}

// Searcher -- опциональная возможность OpenViking для семантического векторного поиска.
type Searcher interface {
	Find(ctx context.Context, query string, limit int) ([]SemanticHit, error)
}

// TieredReader предоставляет чтение уровней L0 (Abstract), L1 (Overview) и L2 (Read).
type TieredReader interface {
	Abstract(ctx context.Context, vikingURI string) (string, error)
	Overview(ctx context.Context, vikingURI string) (string, error)
	Read(ctx context.Context, vikingURI string) (string, error)
}

// Deleter удаляет проекцию ресурса из viking://resources/.
type Deleter interface {
	Rm(ctx context.Context, vikingURI string, recursive bool) error
}

// Relation описывает направленную связь между двумя ресурсами в OpenViking.
type Relation struct {
	URI    string `json:"uri"`
	Reason string `json:"reason,omitempty"`
}

// RelationManager управляет связями между ресурсами под viking://resources/.
type RelationManager interface {
	Relations(ctx context.Context, vikingURI string) ([]Relation, error)
	Link(ctx context.Context, fromURI, toURI, reason string) error
	Unlink(ctx context.Context, fromURI, toURI string) error
}

// ResourceStat содержит метаданные ресурса или каталога OpenViking.
type ResourceStat struct {
	URI   string         `json:"uri"`
	IsDir bool           `json:"is_dir,omitempty"`
	Size  int64          `json:"size,omitempty"`
	Raw   map[string]any `json:"raw,omitempty"`
}

// TreeEntry описывает элемент дерева или каталога OpenViking.
type TreeEntry struct {
	URI   string         `json:"uri"`
	Name  string         `json:"name,omitempty"`
	IsDir bool           `json:"is_dir,omitempty"`
	Raw   map[string]any `json:"raw,omitempty"`
}

// GrepMatch представляет совпадение полнотекстового поиска по дереву OpenViking.
type GrepMatch struct {
	URI     string `json:"uri"`
	Line    int    `json:"line,omitempty"`
	Content string `json:"content,omitempty"`
}

// Browser предоставляет read-only навигацию и поиск по дереву viking://resources/.
type Browser interface {
	Stat(ctx context.Context, vikingURI string) (*ResourceStat, error)
	Ls(ctx context.Context, vikingURI string) ([]TreeEntry, error)
	Tree(ctx context.Context, vikingURI string) ([]TreeEntry, error)
	Grep(ctx context.Context, vikingURI, pattern string) ([]GrepMatch, error)
	Glob(ctx context.Context, vikingURI, pattern string) ([]string, error)
}

// WaitResult отражает итог дренажа фоновых очередей индексации OpenViking.
type WaitResult struct {
	ErrorCount int            `json:"error_count"`
	Errors     []string       `json:"errors,omitempty"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// SyncWaiter дожидается завершения фоновой индексации и построения L0/L1.
type SyncWaiter interface {
	WaitProcessed(ctx context.Context) (*WaitResult, error)
}

// ObserverStatus отражает нормализованное и санитизированное состояние наблюдателя OpenViking.
type ObserverStatus struct {
	Healthy        bool   `json:"healthy"`
	ModelsOK       *bool  `json:"models_ok,omitempty"`
	VikingDBOK     *bool  `json:"vikingdb_ok,omitempty"`
	QueuePending   int    `json:"queue_pending"`
	QueueErrors    int    `json:"queue_errors"`
	DegradedReason string `json:"degraded_reason,omitempty"`
}

// TaskFilter задает параметры выборки фоновых задач OpenViking.
type TaskFilter struct {
	TaskType   string `json:"task_type,omitempty"`
	Status     string `json:"status,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// TaskSummary содержит безопасную проекцию фоновой задачи OpenViking без чувствительных данных.
type TaskSummary struct {
	TaskID     string `json:"task_id"`
	TaskType   string `json:"task_type,omitempty"`
	Status     string `json:"status,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Observer предоставляет read-only диагностику подсистем и фоновых задач OpenViking.
type Observer interface {
	Status(ctx context.Context) (*ObserverStatus, error)
	QueueStatus(ctx context.Context) (map[string]any, error)
	ModelsStatus(ctx context.Context) (map[string]any, error)
	VikingDBStatus(ctx context.Context) (map[string]any, error)
	ListTasks(ctx context.Context, filter TaskFilter) ([]TaskSummary, error)
}

// ConsistencyReport отражает результат проверки согласованности файловой системы и векторного индекса.
type ConsistencyReport struct {
	URI        string         `json:"uri"`
	Consistent bool           `json:"consistent"`
	IssueCount int            `json:"issue_count"`
	Summary    string         `json:"summary,omitempty"`
	Breakdown  map[string]int `json:"breakdown,omitempty"`
}

// ReindexOptions задает параметры операторской переиндексации поддерева viking://resources.
type ReindexOptions struct {
	Mode      string `json:"mode,omitempty"`
	Wait      bool   `json:"wait,omitempty"`
	Force     bool   `json:"force,omitempty"`
	Recursive *bool  `json:"recursive,omitempty"`
}

// ReindexResult отражает итог запуска переиндексации OpenViking.
type ReindexResult struct {
	URI    string `json:"uri"`
	TaskID string `json:"task_id,omitempty"`
	Status string `json:"status,omitempty"`
	Queued bool   `json:"queued"`
}

// ConsistencyManager управляет проверкой консистентности и переиндексацией под viking://resources.
type ConsistencyManager interface {
	CheckConsistency(ctx context.Context, vikingURI string) (*ConsistencyReport, error)
	Reindex(ctx context.Context, vikingURI string, opts ReindexOptions) (*ReindexResult, error)
}

// BatchResource описывает один очищенный Markdown-документ для пакетной публикации в OpenViking.
type BatchResource struct {
	URI      string
	Title    string
	Markdown string
	Meta     map[string]any
}

// BatchPublisher публикует набор ресурсов под viking://resources через BatchWrite.
type BatchPublisher interface {
	BatchPutResources(ctx context.Context, rootURI string, items []BatchResource) error
}

// DirectoryIndexer поддерживает L0/L1 индекс каталогов без перезаписи существующих VLM-саммари.
type DirectoryIndexer interface {
	EnsureDirectoryIndex(ctx context.Context, dirURI, fallbackAbstract string) error
}
