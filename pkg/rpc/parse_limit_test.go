package rpc

import (
	"strings"
	"testing"
)

func TestParseRequests_EnforcesBatchLimit(t *testing.T) {
	item := `{"jsonrpc":"2.0","id":1,"method":"common:getVersion"}`
	okBatch := "[" + strings.Repeat(item+",", MaxBatchRequests-1) + item + "]"
	reqs, err := ParseRequests([]byte(okBatch))
	if err != nil {
		t.Fatalf("expected batch of %d to succeed, got %v", MaxBatchRequests, err)
	}
	if len(reqs) != MaxBatchRequests {
		t.Fatalf("expected %d requests, got %d", MaxBatchRequests, len(reqs))
	}

	tooBig := "[" + strings.Repeat(item+",", MaxBatchRequests) + item + "]"
	if _, err := ParseRequests([]byte(tooBig)); err == nil {
		t.Fatalf("expected batch of %d to be rejected", MaxBatchRequests+1)
	}
}
