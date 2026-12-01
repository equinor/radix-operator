package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/equinor/radix-operator/job-scheduler/models"
	"github.com/stretchr/testify/assert"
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
