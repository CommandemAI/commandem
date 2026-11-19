package main

// TestContractChatArchiveMirrorsChatArchiveTypes is the drift guard for
// contract.ChatArchivePage/Message/Detail/Work (see
// internal/contract/chatarchive.go's doc comment for why they're MIRRORS
// of internal/chatarchive's types rather than type aliases). It asserts
// field-for-field parity -- JSON name, full tag, and underlying kind -- in
// both directions via reflection, the same pattern
// TestChatEventMirrorsAgentsType already uses for ChatEvent/
// agents.ChatEvent, reusing this file's jsonFields helper (defined in
// contract_chatevent_test.go, same package).
import (
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatarchive"
	"github.com/CommandemAI/commandem/internal/contract"
)

func assertMirrorsFields(t *testing.T, sourceName string, source reflect.Type, mirrorName string, mirror reflect.Type) {
	t.Helper()
	sourceFields := jsonFields(source)
	mirrorFields := jsonFields(mirror)
	for name, sf := range sourceFields {
		mf, ok := mirrorFields[name]
		if !ok {
			t.Errorf("%s field %s (json %q) has no %s counterpart -- add it to internal/contract/chatarchive.go", sourceName, sf.goName, name, mirrorName)
			continue
		}
		if sf.tag != mf.tag {
			t.Errorf("json tag for %q: %s.%s has %q, %s.%s has %q", name, sourceName, sf.goName, sf.tag, mirrorName, mf.goName, mf.tag)
		}
		if sf.kind != mf.kind {
			t.Errorf("kind for %q: %s.%s is %s, %s.%s is %s", name, sourceName, sf.goName, sf.kind, mirrorName, mf.goName, mf.kind)
		}
	}
	for name, mf := range mirrorFields {
		if _, ok := sourceFields[name]; !ok {
			t.Errorf("%s field %s (json %q) has no %s counterpart -- it describes a shape %s doesn't have", mirrorName, mf.goName, name, sourceName, sourceName)
		}
	}
}

func TestContractChatArchiveMirrorsChatArchiveTypes(t *testing.T) {
	assertMirrorsFields(t, "chatarchive.Page", reflect.TypeOf(chatarchive.Page{}), "contract.ChatArchivePage", reflect.TypeOf(contract.ChatArchivePage{}))
	assertMirrorsFields(t, "chatarchive.Message", reflect.TypeOf(chatarchive.Message{}), "contract.ChatArchiveMessage", reflect.TypeOf(contract.ChatArchiveMessage{}))
	assertMirrorsFields(t, "chatarchive.Detail", reflect.TypeOf(chatarchive.Detail{}), "contract.ChatArchiveDetail", reflect.TypeOf(contract.ChatArchiveDetail{}))
	assertMirrorsFields(t, "chatarchive.Work", reflect.TypeOf(chatarchive.Work{}), "contract.ChatArchiveWork", reflect.TypeOf(contract.ChatArchiveWork{}))
}
