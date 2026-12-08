package runner

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestOutpostDecisionCacheFirstWaiterCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := newOutpostDecisionCache(0)
		firstCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		release := make(chan struct{})
		var firstErr, secondErr error
		var secondResult ForwardAuthResult
		go func() {
			_, firstErr = cache.do(firstCtx, "key", func(ctx context.Context) (ForwardAuthResult, error) {
				select {
				case <-ctx.Done():
					return ForwardAuthResult{}, ctx.Err()
				case <-release:
					return ForwardAuthResult{Decision: "allow"}, nil
				}
			})
		}()
		synctest.Wait()
		go func() {
			secondResult, secondErr = cache.do(t.Context(), "key", func(context.Context) (ForwardAuthResult, error) {
				t.Error("the second waiter started another check")
				return ForwardAuthResult{}, errOutpostUnavailable
			})
		}()
		synctest.Wait()

		cancel()
		synctest.Wait()
		if !errors.Is(firstErr, context.Canceled) {
			t.Errorf("first waiter error = %v, want context.Canceled before releasing the check", firstErr)
		}
		close(release)
		synctest.Wait()
		if secondErr != nil || secondResult.Decision != "allow" {
			t.Errorf("second waiter = %#v, %v, want the shared allow result", secondResult, secondErr)
		}
	})
}

func TestOutpostDecisionCacheRecoversAfterPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := newOutpostDecisionCache(0)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		release := make(chan struct{})
		var firstErr, secondErr error
		go func() {
			_, firstErr = cache.do(ctx, "key", func(context.Context) (ForwardAuthResult, error) {
				<-release
				panic("test upstream panic")
			})
		}()
		synctest.Wait()
		go func() {
			_, secondErr = cache.do(ctx, "key", func(context.Context) (ForwardAuthResult, error) {
				t.Error("the second waiter started another check")
				return ForwardAuthResult{}, nil
			})
		}()
		synctest.Wait()
		close(release)
		synctest.Wait()

		if !errors.Is(firstErr, errOutpostUnavailable) || !errors.Is(secondErr, errOutpostUnavailable) {
			t.Errorf("panic errors = %v, %v, want both waiters to receive %v", firstErr, secondErr, errOutpostUnavailable)
		}
		result, err := cache.do(ctx, "key", func(context.Context) (ForwardAuthResult, error) {
			return ForwardAuthResult{Decision: "allow"}, nil
		})
		if err != nil || result.Decision != "allow" {
			t.Errorf("retry after panic = %#v, %v, want allow", result, err)
		}
	})
}
