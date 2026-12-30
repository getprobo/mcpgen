package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMustUnmarshalSchema(t *testing.T) {
	s := MustUnmarshalSchema(`{"type": "object", "required": ["id"], "x-custom": 1}`)
	assert.Equal(t, "object", s.Type)
	assert.Equal(t, []string{"id"}, s.Required)
	assert.Contains(t, s.Extra, "x-custom")

	assert.Panics(t, func() { MustUnmarshalSchema(`{`) })
}

func connect(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	return session
}

func TestAddPrompt(t *testing.T) {
	type args struct {
		Topic string  `json:"topic"`
		Tone  *string `json:"tone,omitempty"`
	}

	var (
		got        args
		handlerErr error
	)

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	AddPrompt(server, &mcp.Prompt{Name: "help"},
		func(_ context.Context, _ *mcp.GetPromptRequest, a args) (*mcp.GetPromptResult, error) {
			got = a
			return &mcp.GetPromptResult{Description: "about " + a.Topic}, handlerErr
		})
	AddPrompt(server, &mcp.Prompt{Name: "count"},
		func(context.Context, *mcp.GetPromptRequest, struct {
			Count int `json:"count"`
		}) (*mcp.GetPromptResult, error) {
			t.Error("handler must not run when arguments cannot be decoded")
			return &mcp.GetPromptResult{}, nil
		})
	session := connect(t, server)

	t.Run("typed arguments", func(t *testing.T) {
		res, err := session.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "help", Arguments: map[string]string{"topic": "go", "tone": "dry"}})
		require.NoError(t, err)
		assert.Equal(t, "about go", res.Description)
		assert.Equal(t, "go", got.Topic)
		require.NotNil(t, got.Tone)
		assert.Equal(t, "dry", *got.Tone)
	})

	t.Run("no arguments", func(t *testing.T) {
		_, err := session.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "help"})
		require.NoError(t, err)
		assert.Equal(t, args{}, got)
	})

	t.Run("handler error", func(t *testing.T) {
		handlerErr = errors.New("no such topic")
		_, err := session.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "help"})
		require.ErrorContains(t, err, "no such topic")
	})

	t.Run("undecodable arguments", func(t *testing.T) {
		_, err := session.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "count", Arguments: map[string]string{"count": "1"}})
		require.Error(t, err)
	})
}

func TestDefaultRecoverFunc(t *testing.T) {
	err := DefaultRecoverFunc(context.Background(), "secret detail")
	require.EqualError(t, err, "internal system error", "the panic value must not leak to clients")
}

func TestOmittable_UnmarshalJSON_WrongType(t *testing.T) {
	var v struct {
		Age Omittable[int] `json:"age"`
	}

	err := json.Unmarshal([]byte(`{"age": "old"}`), &v)
	require.ErrorContains(t, err, "failed to unmarshal omittable value")

	_, ok := v.Age.Value()
	assert.False(t, ok)
}
