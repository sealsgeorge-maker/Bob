package transfer

import (
	"fmt"
	"io"
	"sync"
)

// FetchChunk returns a reader for the byte range [offset, offset+length). The caller closes the reader.
type FetchChunk func(offset, length int64) (io.ReadCloser, error)

// ParallelRangeDownload fetches content in parallel via range requests and writes each chunk at its
// byte offset using dest.WriteAt. Memory use stays on the order of concurrency×chunkSize because a
// chunk buffer is released as soon as it is written, unlike a full-file reordering buffer.
//
// dest must support concurrent non-overlapping WriteAt calls (for example *os.File on Unix).
// fetchChunk is called for each chunk; the caller closes each returned reader. dest is never closed.
// chunkSize and concurrency must be positive; use at least 1 for concurrency.
func ParallelRangeDownload(contentLength, chunkSize int64, concurrency int, dest io.WriterAt, fetchChunk FetchChunk) error {
	if chunkSize <= 0 {
		chunkSize = 1
	}
	if chunkSize > contentLength {
		chunkSize = contentLength
	}
	if concurrency < 1 {
		concurrency = 1
	}

	var chunks []struct{ offset, length int64 }
	for offset := int64(0); offset < contentLength; offset += chunkSize {
		length := chunkSize
		if offset+length > contentLength {
			length = contentLength - offset
		}
		chunks = append(chunks, struct{ offset, length int64 }{offset, length})
	}

	var firstErr error
	var firstErrOnce sync.Once
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for _, cnk := range chunks {
		wg.Add(1)
		sem <- struct{}{}
		go func(offset, length int64) {
			defer wg.Done()
			defer func() { <-sem }()

			reader, err := fetchChunk(offset, length)
			if err != nil {
				firstErrOnce.Do(func() { firstErr = err })
				return
			}
			data, err := io.ReadAll(reader)
			_ = reader.Close()
			if err != nil {
				firstErrOnce.Do(func() { firstErr = err })
				return
			}
			if int64(len(data)) != length {
				firstErrOnce.Do(func() {
					firstErr = fmt.Errorf("chunk read size mismatch at offset %d: got %d bytes, want %d", offset, len(data), length)
				})
				return
			}
			n, err := dest.WriteAt(data, offset)
			if err != nil {
				firstErrOnce.Do(func() { firstErr = err })
				return
			}
			if int64(n) != length {
				firstErrOnce.Do(func() {
					firstErr = fmt.Errorf("chunk write size mismatch at offset %d: wrote %d bytes, want %d", offset, n, length)
				})
			}
		}(cnk.offset, cnk.length)
	}
	wg.Wait()
	return firstErr
}
