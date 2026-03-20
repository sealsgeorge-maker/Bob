package helpers

// Default sizes for cache-extractor and cache-archiver transfer tuning (overridden by CLI / env).
const (
	defaultCacheTransferBufferSize = 4 * 1024 * 1024  // 4 MiB
	defaultCacheChunkSize          = 16 * 1024 * 1024 // 16 MiB
	defaultCacheConcurrency        = 16
)
