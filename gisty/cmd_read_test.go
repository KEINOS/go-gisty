package gisty

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cli/cli/v2/pkg/cmd/gist/view"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	readTestGistID  = "5b10b34f87955dfc86d310cd623a61d1"
	readTestGistURL = "https://gist.github.com/" + readTestGistID
)

type readTransport func(*http.Request) (*http.Response, error)

func (transport readTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func newReadFixture(t *testing.T, transport readTransport) *Gisty {
	t.Helper()

	obj := NewGisty()
	obj.Factory.HttpClient = func() (*http.Client, error) {
		if transport == nil {
			t.Error("unexpected HTTP client creation")

			return nil, http.ErrNotSupported
		}

		client := new(http.Client)
		client.Transport = transport

		return client, nil
	}

	return obj
}

func gistResponse(data any) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json")

	err := json.NewEncoder(rec).Encode(data)
	if err != nil {
		return nil, WrapIfErr(err, "encode gist fixture")
	}

	return rec.Result(), nil
}

func TestGisty_Read_golden(t *testing.T) {
	t.Parallel()

	obj := newReadFixture(t, func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, http.MethodGet, req.Method)
		assert.True(t, strings.HasSuffix(req.URL.Path, "/gists/"+readTestGistID), req.URL.Path)

		return gistResponse(map[string]any{
			"id":          readTestGistID,
			"description": "this is a dummy gist",
			"public":      true,
			"html_url":    readTestGistURL,
			"files": map[string]any{
				"file1.txt": map[string]string{
					"filename": "file1.txt",
					"language": "Text",
					"type":     "text/plain",
					"content":  "This is the content of the file1.",
				},
			},
		})
	})

	gist, err := obj.Read(readTestGistURL)

	require.NoError(t, err)
	require.Len(t, gist.Files, 1)
	require.NotNil(t, gist.Files["file1.txt"])
	assert.Equal(t, readTestGistID, gist.ID)
	assert.Equal(t, "this is a dummy gist", gist.Description)
	assert.Equal(t, readTestGistURL, gist.HTMLURL)
	assert.Equal(t, "file1.txt", gist.Files["file1.txt"].Filename)
	assert.Equal(t, "text/plain", gist.Files["file1.txt"].Type)
	assert.Equal(t, "Text", gist.Files["file1.txt"].Language)
}

func TestGisty_Read_on_error(t *testing.T) {
	t.Parallel()

	obj := NewGisty()

	obj.AltFunctions.Read = func(*view.ViewOptions) error {
		return NewErr("forced error")
	}

	gist, err := obj.Read(readTestGistID)

	require.Error(t, err)
	require.Nil(t, gist, "gist should be nil on error")
	require.Contains(t, err.Error(), "failed to read gist")
	require.Contains(t, err.Error(), "forced error")
}

func TestGisty_Read_invalid_url(t *testing.T) {
	t.Parallel()

	obj := newReadFixture(t, nil)

	// URL with control characters.
	gist, err := obj.Read(readTestGistURL + "\n")

	require.Error(t, err)
	require.Nil(t, gist, "gist should be nil on error")
	require.Contains(t, err.Error(), "failed to read gist")
	require.Contains(t, err.Error(), "failed to execute readRun function")
	require.Contains(t, err.Error(), "failed to parse gist ID from URL")
}

func TestGisty_Read_empty_gist(t *testing.T) {
	t.Parallel()

	obj := newReadFixture(t, nil)

	// Empty gist URL
	gist, err := obj.Read("")

	require.Error(t, err)
	require.Nil(t, gist, "returned gist object should be nil on error")
	require.Contains(t, err.Error(), "failed to read gist")
	require.Contains(t, err.Error(), "failed to execute readRun function")
	require.Contains(t, err.Error(), "no gist specified")
}

// ----------------------------------------------------------------------------
//  readRun()
// ----------------------------------------------------------------------------

func Test_readRun_fail_create_http_client(t *testing.T) {
	t.Parallel()

	//nolint:exhaustruct // Missing fields are ok here.
	opts := new(view.ViewOptions)
	opts.Selector = readTestGistID
	opts.HttpClient = func() (*http.Client, error) {
		return nil, NewErr("forced error")
	}

	gist, err := readRun(opts)

	require.Error(t, err)
	require.Nil(t, gist, "returned gist object should be nil on error")
	require.Contains(t, err.Error(), "failed to create http client")
	require.Contains(t, err.Error(), "forced error")
}

func Test_readRun_fail_get_gist(t *testing.T) {
	t.Parallel()

	obj := newReadFixture(t, func(*http.Request) (*http.Response, error) {
		return nil, NewErr("forced error")
	})

	gist, err := obj.Read(readTestGistID)

	require.Error(t, err)
	require.Nil(t, gist, "returned gist object should be nil on error")
	require.Contains(t, err.Error(), "failed to get gist")
	require.Contains(t, err.Error(), "forced error")
}

func TestGisty_Read_invalid_url_concurrent(t *testing.T) {
	t.Parallel()

	const (
		workers = 4
		reads   = 10
	)

	for range workers {
		t.Run("worker", func(t *testing.T) {
			t.Parallel()

			for range reads {
				obj := newReadFixture(t, nil)

				gist, err := obj.Read(readTestGistURL + "\n")

				require.ErrorContains(t, err, "failed to parse gist ID from URL")
				require.Nil(t, gist)
			}
		})
	}
}

func TestGisty_Read_independent_clients(t *testing.T) {
	t.Parallel()

	const failure = "failure"

	for _, description := range []string{"first", "second", failure} {
		t.Run(description, func(t *testing.T) {
			t.Parallel()

			obj := newReadFixture(t, func(*http.Request) (*http.Response, error) {
				if description == failure {
					return nil, NewErr("client failure")
				}

				return gistResponse(map[string]string{"description": description})
			})

			gist, err := obj.Read(readTestGistID)
			if description == failure {
				require.ErrorContains(t, err, "client failure")
				require.Nil(t, gist)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, description, gist.Description)
		})
	}
}
