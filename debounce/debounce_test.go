//go:build !integration

package debounce

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDebouncer(t *testing.T) {
	tests := map[string]struct {
		timeout time.Duration
		maxHits int
		assert  func(t *testing.T, d *Debouncer)
	}{
		"default values": {
			assert: func(t *testing.T, d *Debouncer) {
				require.Equal(t, defaultTimeout, d.timeout)
				require.Equal(t, defaultMaxHits, d.maxHits)
			},
		},
		"default values calls fn immediately always": {
			assert: func(t *testing.T, d *Debouncer) {
				var called int
				err := d.Do(func() error {
					called++
					return nil
				})
				require.NoError(t, err)
				require.Equal(t, 1, called)

				errValue := fmt.Errorf("err")
				err = d.Do(func() error {
					called++
					return errValue
				})
				require.Error(t, errValue, err)
				require.Equal(t, 2, called)
			},
		},
		"default timeout maxHits 2, calls fn after two calls": {
			maxHits: 2,
			timeout: 10 * time.Minute,
			assert: func(t *testing.T, d *Debouncer) {
				var called int
				var firstFuncReturned int64
				go func() {
					err := d.Do(func() error {
						called++
						return nil
					})
					atomic.StoreInt64(&firstFuncReturned, 1)
					require.NoError(t, err)
				}()

				time.Sleep(time.Second)
				require.Equal(t, 0, called)

				errValue := fmt.Errorf("err")
				err := d.Do(func() error {
					// the previous Do call must have returned before this function is called
					// sleep to give time for the scheduler to run that goroutine
					time.Sleep(500 * time.Millisecond)
					require.Equal(t, int64(1), atomic.LoadInt64(&firstFuncReturned))

					called++
					return errValue
				})

				require.Error(t, errValue, err)
				require.Equal(t, 1, called)
			},
		},
		"10 maxHits, timeout of 2s, should call second fn after 2 seconds": {
			timeout: 2 * time.Second,
			maxHits: 10,
			assert: func(t *testing.T, d *Debouncer) {
				var called int
				var firstFuncReturned int64
				go func() {
					err := d.Do(func() error {
						called++
						return nil
					})
					atomic.StoreInt64(&firstFuncReturned, 1)
					require.NoError(t, err)
				}()

				time.Sleep(time.Second)
				require.Equal(t, 0, called)

				errValue := fmt.Errorf("err")

				startTime := time.Now()
				var calledTime time.Time
				err := d.Do(func() error {
					calledTime = time.Now()
					require.Equal(t, int64(1), atomic.LoadInt64(&firstFuncReturned))
					called++
					return errValue
				})

				require.WithinDuration(t, startTime, calledTime, 3*time.Second)

				require.Error(t, errValue, err)
				require.Equal(t, 1, called)
			},
		},
		"2 maxHits, timeout of 5s, hits are reached first, should call fn on second call": {
			timeout: 5 * time.Second,
			maxHits: 2,
			assert: func(t *testing.T, d *Debouncer) {
				var called int
				var firstFuncReturned int64
				go func() {
					err := d.Do(func() error {
						called++
						return nil
					})
					atomic.StoreInt64(&firstFuncReturned, 1)
					require.NoError(t, err)
				}()

				time.Sleep(time.Second)
				require.Equal(t, 0, called)

				errValue := fmt.Errorf("err")

				startTime := time.Now()
				var calledTime time.Time
				err := d.Do(func() error {
					calledTime = time.Now()
					time.Sleep(time.Second)
					require.Equal(t, int64(1), atomic.LoadInt64(&firstFuncReturned))
					called++
					return errValue
				})

				require.WithinDuration(t, startTime, calledTime, time.Second)

				require.Error(t, errValue, err)
				require.Equal(t, 1, called)
			},
		},
		"should not call fn while previous fn is running": {
			timeout: time.Minute,
			maxHits: 1,
			assert: func(t *testing.T, d *Debouncer) {
				called := make(chan struct{})
				go func() {
					_ = d.Do(func() error {
						called <- struct{}{}
						time.Sleep(2 * time.Second)
						return nil
					})
				}()

				<-called

				startTime := time.Now()
				var calledTime time.Time
				_ = d.Do(func() error {
					calledTime = time.Now()
					return nil
				})

				diff := calledTime.Sub(startTime)
				require.True(t, diff > time.Second && diff <= time.Duration(2.5*float64(time.Second)))
			},
		},
		"called 10 times concurrently, only last fn is executed": {
			maxHits: 10,
			timeout: time.Minute,
			assert: func(t *testing.T, d *Debouncer) {
				var fnsCalled int64
				for i := 0; i < 9; i++ {
					go func() {
						_ = d.Do(func() error {
							atomic.AddInt64(&fnsCalled, 1)
							return nil
						})
					}()
				}

				time.Sleep(time.Second)

				fnCalled := make(chan struct{})
				go func() {
					_ = d.Do(func() error {
						close(fnCalled)
						return nil
					})
				}()

				<-fnCalled
				require.Equal(t, int64(0), atomic.LoadInt64(&fnsCalled))
			},
		},
		"multiple calls should not block each other": {
			maxHits: 2,
			timeout: time.Second,
			assert: func(t *testing.T, d *Debouncer) {
				done := make(chan struct{})
				var firstCallErr error
				go func() {
					close(done)

					firstCallErr = d.Do(func() error {
						return errors.New("err")
					})
				}()

				<-done

				startedAt := time.Now()
				var executedAt time.Time
				_ = d.Do(func() error {
					executedAt = time.Now()
					return nil
				})

				require.WithinDuration(t, startedAt, executedAt, 50*time.Millisecond)
				require.Nil(t, firstCallErr)
			},
		},
		"stress many hits with very short timeout": {
			maxHits: 5,
			timeout: 10 * time.Millisecond,
			assert: func(t *testing.T, d *Debouncer) {
				pool := make(chan struct{}, 500)
				for i := 0; i < cap(pool); i++ {
					pool <- struct{}{}
				}

				var wg sync.WaitGroup

				for i := 0; i < 50000; i++ {
					<-pool
					wg.Add(1)
					go func() {
						defer func() {
							pool <- struct{}{}
							wg.Done()
						}()
						require.NotPanics(t, func() {
							_ = d.Do(func() error {
								time.Sleep(time.Millisecond)
								return nil
							})
						})
					}()
				}

				wg.Wait()

				e := errors.New("err")
				err := d.Do(func() error {
					return e
				})

				require.ErrorIs(t, e, err)
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			t.Parallel()
			tt.assert(t, New(tt.timeout, tt.maxHits))
		})
	}
}
