package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The API returns source.kinesis.timestamp as a JSON number of Unix seconds. Decoding it into
// a string made every read of an AT_TIMESTAMP pipe fail.
// https://github.com/ClickHouse/terraform-provider-clickhouse/issues/847
func TestGetClickPipe_KinesisTimestamp(t *testing.T) {
	getKinesisSource := func(t *testing.T, timestamp string) *ClickPipeKinesisSource {
		t.Helper()
		client, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"result":{"id":"pipe-1","source":{"kinesis":{` +
				`"format":"JSONEachRow","streamName":"example-stream","region":"us-east-1",` +
				`"iteratorType":"AT_TIMESTAMP","timestamp":` + timestamp + `,"authentication":"IAM_ROLE"}}}}`))
		})

		clickPipe, err := client.GetClickPipe(context.Background(), testServiceID, "pipe-1")
		require.NoError(t, err)
		require.NotNil(t, clickPipe.Source.Kinesis)
		return clickPipe.Source.Kinesis
	}

	t.Run("number", func(t *testing.T) {
		kinesis := getKinesisSource(t, "1771891200")
		require.NotNil(t, kinesis.Timestamp)
		assert.Equal(t, int64(1771891200), *kinesis.Timestamp)
	})

	t.Run("null", func(t *testing.T) {
		assert.Nil(t, getKinesisSource(t, "null").Timestamp)
	})
}
