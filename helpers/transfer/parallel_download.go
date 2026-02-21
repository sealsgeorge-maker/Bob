package transfer

import (
	"fmt"
	"io"
	"sync"
)

// FetchChunk returns a reader for the byte range [offset, offset+length). The caller must close the reader.
type FetchChunk func(offset, length int64) (io.ReadCloser, error)

// ParallelRangeDownload fetches content in parallel via range requests and writes to dest in order.
// fetchChunk is called for each chunk; the caller closes each returned reader. dest is never closed.
// chunkSize and concurrency must be positive; use at least 1 for concurrency.
//
//nolint:gocognit // parallel writer + downloader loop and error aggregation
func ParallelRangeDownload(contentLength, chunkSize int64, concurrency int, dest io.Writer, fetchChunk FetchChunk) error {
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
	numChunks := len(chunks)
	ch := make(chan struct {
		index int
		data  []byte
	}, numChunks)
	doneWrite := make(chan error, 1)

	go func() {
		pending := make(map[int][]byte)
		next := 0
		for r := range ch {
			pending[r.index] = r.data
			for pending[next] != nil {
				_, err := dest.Write(pending[next])
				delete(pending, next)
				next++
				if err != nil {
					doneWrite <- err
					return
				}
			}
		}
		if next != numChunks {
			doneWrite <- fmt.Errorf("incomplete: wrote %d of %d chunks", next, numChunks)
			return
		}
		doneWrite <- nil
	}()

	var firstErr error
	var firstErrOnce sync.Once
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, cnk := range chunks {
		wg.Add(1)
		sem <- struct{}{}
		go func(index int, offset, length int64) {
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
			ch <- struct {
				index int
				data  []byte
			}{index, data}
		}(i, cnk.offset, cnk.length)
	}
	wg.Wait()
	close(ch)
	writeErr := <-doneWrite
	if firstErr != nil {
		return firstErr
	}
	return writeErr
}
