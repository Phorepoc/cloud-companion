// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package store

import "testing"

func TestSMSReadStateAndHistory(t *testing.T) {
	st := OpenTest(t)
	n, err := st.SMSUpload("phone", []SMS{
		{DevMsgID: "1", Number: "+49 171 1234567", Dir: "in", Body: "hi", TS: 1, Unread: true},
		{DevMsgID: "2", Number: "0171 1234567", Dir: "out", Body: "hello", TS: 2},
		{DevMsgID: "3", Number: "+30 69 12345678", Dir: "in", Body: "yo", TS: 3, Unread: true},
	})
	if err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if u := st.SMSUnread(); u["711234567"] != 1 || u["912345678"] != 1 {
		t.Fatalf("unread %v", u)
	}
	keys, _ := st.SMSReadByIDs("phone", []string{"1", "2", "nope"})
	if len(keys) != 1 || keys[0] != "711234567" {
		t.Fatalf("read by ids %v", keys)
	}
	if again, _ := st.SMSReadByIDs("phone", []string{"1"}); len(again) != 0 {
		t.Fatal("reading twice changed something")
	}
	if ch, _ := st.SMSRead("912345678"); !ch {
		t.Fatal("read on the web changed nothing")
	}
	if len(st.SMSUnread()) != 0 {
		t.Fatal("still unread")
	}
	st.SMSQueue("phone", "+49 171 1234567", "not sent yet")
	h := st.SMSHistory(0, 2)
	if len(h) != 2 || h[0].DevMsgID != "1" {
		t.Fatalf("page 1 %+v", h)
	}
	h2 := st.SMSHistory(h[1].ID, 10)
	if len(h2) != 1 || h2[0].DevMsgID != "3" {
		t.Fatalf("page 2 (queued left out) %+v", h2)
	}
}
