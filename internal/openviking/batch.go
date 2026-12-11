package openviking

import (
	"context"
	"sort"
	"strings"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
)

const (
	maxBatchWriteItems = 50
	maxBatchWriteBytes = 1 << 20 // 1 MiB на один BatchWrite-чанк
)

// BatchPutResources публикует набор очищенных Markdown-документов под viking://resources
// батчами через официальный SDK BatchWrite с валидацией URI, circuit breaker и retry на 409 path_busy.
func (c *Client) BatchPutResources(ctx context.Context, rootURI string, items []BatchResource) error {
	if len(items) == 0 {
		return nil
	}
	cleanRoot, err := validateConsistencyURI(rootURI)
	if err != nil {
		return err
	}

	// Валидируем ВСЕ URI до отправки первого HTTP-запроса (fail-closed).
	ops := make([]ovsdk.BatchWriteOperation, 0, len(items))
	opSizes := make([]int, 0, len(items))
	for _, it := range items {
		if err := validateResourceURI(it.URI, false); err != nil {
			return err
		}
		content := formatResourceContent(it.Title, it.Markdown)
		ops = append(ops, ovsdk.BatchWriteOperation{
			URI:     it.URI,
			Content: &content,
			Mode:    "replace",
			Tags:    extractSafeTags(it.Meta),
		})
		opSizes = append(opSizes, len(it.URI)+len(content))
	}
	if c.baseURL == "" {
		return nil
	}

	chunks := splitBatchOperations(ops, opSizes, maxBatchWriteItems, maxBatchWriteBytes)
	timeout := max(c.writeTimeout, c.waitTimeout)
	waitFalse := false

	for _, chunk := range chunks {
		_, err := doSDKWriteRetry(c, ctx, "batch_put", cleanRoot, timeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
			return sdk.BatchWrite(opCtx, cleanRoot, chunk, &ovsdk.BatchWriteOptions{
				Wait:            &waitFalse,
				DeferProcessing: false,
			})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// EnsureDirectoryIndex гарантирует наличие L0/L1 индекса каталога под viking://resources,
// сохраняя существующие VLM-саммари и используя fallbackAbstract только при их отсутствии.
func (c *Client) EnsureDirectoryIndex(ctx context.Context, dirURI, fallbackAbstract string) error {
	cleanDir, err := validateConsistencyURI(dirURI)
	if err != nil {
		return err
	}
	if c.baseURL == "" {
		return nil
	}
	waitFalse := false
	_, err = doSDKWriteRetry(c, ctx, "ensure_directory_index", cleanDir, c.writeTimeout, func(opCtx context.Context, sdk *ovsdk.Client) (map[string]any, error) {
		return sdk.EnsureDirectoryIndex(opCtx, cleanDir, fallbackAbstract, &ovsdk.EnsureDirectoryIndexOptions{
			Wait: &waitFalse,
		})
	})
	if isDirectoryIndexBusyConflict(err) {
		return nil
	}
	return err
}

func isDirectoryIndexBusyConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "409") ||
		strings.Contains(msg, "resourcebusyerror") ||
		strings.Contains(msg, "conflict")
}

func formatResourceContent(title, markdown string) string {
	if title != "" && !strings.HasPrefix(strings.TrimSpace(markdown), "#") {
		return "# " + title + "\n\n" + markdown
	}
	return markdown
}

func extractSafeTags(meta map[string]any) []string {
	var tags []string
	for k, v := range meta {
		if s, ok := v.(string); ok && isSafeTagToken(k) && isSafeTagToken(s) {
			tags = append(tags, k+"="+s)
		}
	}
	sort.Strings(tags)
	return tags
}

func splitBatchOperations(ops []ovsdk.BatchWriteOperation, sizes []int, maxItems, maxBytes int) [][]ovsdk.BatchWriteOperation {
	if len(ops) == 0 {
		return nil
	}
	var chunks [][]ovsdk.BatchWriteOperation
	start := 0
	curBytes := 0
	for i := range ops {
		sz := sizes[i]
		if i > start && ((i-start) >= maxItems || (maxBytes > 0 && curBytes+sz > maxBytes)) {
			chunks = append(chunks, ops[start:i])
			start = i
			curBytes = 0
		}
		curBytes += sz
	}
	chunks = append(chunks, ops[start:])
	return chunks
}

var (
	_ BatchPublisher   = (*Client)(nil)
	_ DirectoryIndexer = (*Client)(nil)
)
