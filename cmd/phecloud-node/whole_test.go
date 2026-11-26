// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

// 2026-11-26: a frame typed as JSON went out with its id as a float, and the server refused it ("cannot unmarshal primitives into
// proto.Chat.id of type int"). Whole numbers go out as integers, nested ones too; fractions stay as they are.
func TestFramesKeepWholeNumbersWhole(t *testing.T) {
	var f map[string]any
	json.Unmarshal([]byte(`{"t":"chat","id":7,"op":"thread","after":12,"limit":50,"x":[1,{"y":2}],"r":0.5}`), &f)
	b, err := cbor.Marshal(whole(f))
	if err != nil {
		t.Fatal(err)
	}
	var c proto.Chat
	if err := cbor.Unmarshal(b, &c); err != nil {
		t.Fatalf("server would refuse it: %v", err)
	}
	if c.ID != 7 || c.After != 12 || c.Limit != 50 {
		t.Fatalf("read back %+v", c)
	}
	if f["r"] != 0.5 || f["x"].([]any)[1].(map[string]any)["y"] != int64(2) {
		t.Fatalf("nested or fractional numbers: %v", f)
	}
}
