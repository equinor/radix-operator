package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/equinor/radix-operator/job-scheduler/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadyHandler(t *testing.T) {
	handler := newReadyHandler()

	t.Run("GET /readyz returns 200 ok", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "ok", rec.Body.String())
	})

	t.Run("unknown path returns 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/other", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
}

func TestEnvReadyPort(t *testing.T) {
	t.Run("defaults to 18081", func(t *testing.T) {
		t.Setenv("READY_PORT", "")
		assert.Equal(t, "18081", models.NewEnv().ReadyPort)
	})

	t.Run("uses READY_PORT when set", func(t *testing.T) {
		t.Setenv("READY_PORT", "9091")
		assert.Equal(t, "9091", models.NewEnv().ReadyPort)
	})
}

func TestRunHTTPServer(t *testing.T) {
	t.Run("serves pprof when handler is nil and shuts down on cancel", func(t *testing.T) {
		ln, err := net.Listen("tcp", ":0")
		require.NoError(t, err)
		port := ln.Addr().(*net.TCPAddr).Port
		require.NoError(t, ln.Close())

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- runHTTPServer(ctx, "profile", fmt.Sprintf(":%d", port), nil)
		}()

		require.Eventually(t, func() bool {
			resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/debug/pprof/", port))
			if err != nil {
				return false
			}
			_ = resp.Body.Close()
			return resp.StatusCode == http.StatusOK
		}, 2*time.Second, 20*time.Millisecond)

		cancel()
		require.NoError(t, <-errCh)
	})
}
