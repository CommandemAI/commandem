package teamkeys

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// Known-answer vectors, committed so a later port (or a refactor) must
// match bytes. Deterministic parts (ids, fingerprints, commitments, roster
// signature, board seal with a pinned nonce) are recomputed and compared
// byte for byte. HPKE wraps and back links use fresh randomness, so their
// vectors are checked in the open direction: the pinned blob must open to
// the pinned key.
//
// Regenerate: COMMANDEM_UPDATE_TEAMKEYS_VECTORS=1 go test -run TestKnownAnswerVectors ./internal/teamkeys
const vectorsPath = "../../contract/vectors/team_keys.v1.json"

type vectorFile struct {
	SchemaVersion int    `json:"schema_version"`
	Note          string `json:"note"`
	Frame         struct {
		Parts  []string `json:"parts_hex"`
		Framed string   `json:"framed_hex"`
	} `json:"frame"`
	Device struct {
		SignSeed    string `json:"sign_seed_hex"`
		EncPrivate  string `json:"enc_private_hex"`
		ID          string `json:"id"`
		SignPub     string `json:"sign_pub_hex"`
		EncPub      string `json:"enc_pub_hex"`
		Fingerprint string `json:"fingerprint"`
	} `json:"device"`
	Root struct {
		Seed        string `json:"seed_hex"`
		Public      string `json:"public_hex"`
		Fingerprint string `json:"fingerprint"`
	} `json:"root"`
	Workspace string `json:"workspace"`
	Keys      struct {
		WK0     string `json:"wk0_hex"`
		WK1     string `json:"wk1_hex"`
		Commit0 string `json:"commit0_hex"`
		Commit1 string `json:"commit1_hex"`
		Aud     string `json:"audience_hex"`
	} `json:"keys"`
	Wrap struct {
		Context string `json:"context"`
		Epoch   uint64 `json:"epoch"`
		Wrap    Wrap   `json:"wrap"`
	} `json:"wrap"`
	Roster        string `json:"roster_signed"`
	KeyPacket     string `json:"key_packet_epoch1_signed"`
	BoardNonce    string `json:"board_nonce_hex"`
	BoardDoc      string `json:"board_doc"`
	Board         string `json:"board_signed"`
	ReservedBoard string `json:"board_reserved_spend_section"`
}

func vh(label string) []byte {
	s := sha256.Sum256([]byte("teamkeys vector " + label))
	return s[:]
}

func pinnedNonces(label string) func() ([]byte, error) {
	i := 0
	return func() ([]byte, error) {
		i++
		return vh(label + string(rune('0'+i)))[:12], nil
	}
}

type vectorWorld struct {
	dev    *DeviceKeys
	root   *RootKey
	wk0    SecretKey
	wk1    SecretKey
	aud    SecretKey
	roster *Roster
	header BoardHeader
}

func newVectorWorld(t *testing.T) vectorWorld {
	t.Helper()
	dev, err := DeviceFromSeeds(vh("device sign"), vh("device enc"))
	if err != nil {
		t.Fatal(err)
	}
	root, _ := RootFromSeed(vh("root"))
	wk0, _ := SecretKeyFromBytes(vh("wk0"))
	wk1, _ := SecretKeyFromBytes(vh("wk1"))
	aud, _ := SecretKeyFromBytes(vh("aud"))
	ws := "ws-vector"
	roster := &Roster{SchemaVersion: 1, Workspace: ws, Version: 2, Epoch: 1, Members: []RosterMember{{
		Subject: "sub-vector", Role: "admin",
		Devices: []RosterDevice{{DevicePublic: dev.Public(), State: DeviceActive}},
	}}, RootHolders: []string{dev.ID()}}
	return vectorWorld{dev: dev, root: root, wk0: wk0, wk1: wk1, aud: aud, roster: roster, header: BoardHeader{
		Workspace: ws, Slot: "slot-vector", Subject: "sub-vector", Device: dev.ID(), Seq: 7, Epoch: 1,
	}}
}

func wire(t *testing.T, s *Signed) string {
	t.Helper()
	raw, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func unwire(t *testing.T, s string) *Signed {
	t.Helper()
	out, err := ParseSigned([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func generateVectors(t *testing.T) vectorFile {
	vw := newVectorWorld(t)
	var f vectorFile
	f.SchemaVersion = SchemaVersion
	f.Note = "teamkeys known-answer vectors; see internal/teamkeys/vectors_test.go for what is byte-exact and what is open-direction"
	f.Workspace = vw.roster.Workspace
	parts := [][]byte{[]byte("ab"), {}, []byte("c")}
	for _, p := range parts {
		f.Frame.Parts = append(f.Frame.Parts, hex.EncodeToString(p))
	}
	f.Frame.Framed = hex.EncodeToString(frame(parts...))
	pub := vw.dev.Public()
	f.Device.SignSeed, f.Device.EncPrivate = hex.EncodeToString(vh("device sign")), hex.EncodeToString(vh("device enc"))
	f.Device.ID, f.Device.SignPub, f.Device.EncPub = pub.ID, hex.EncodeToString(pub.SignPub), hex.EncodeToString(pub.EncPub)
	f.Device.Fingerprint = pub.Fingerprint()
	f.Root.Seed, f.Root.Public = hex.EncodeToString(vh("root")), hex.EncodeToString(vw.root.Public())
	f.Root.Fingerprint = RootFingerprint(vw.root.Public())
	f.Keys.WK0, f.Keys.WK1, f.Keys.Aud = hex.EncodeToString(vw.wk0.Bytes()), hex.EncodeToString(vw.wk1.Bytes()), hex.EncodeToString(vw.aud.Bytes())
	f.Keys.Commit0 = hex.EncodeToString(vw.wk0.Commit(f.Workspace, 0))
	f.Keys.Commit1 = hex.EncodeToString(vw.wk1.Commit(f.Workspace, 1))
	w, err := WrapSecret(WrapContextWorkspace, pub, vw.wk1.Bytes(), wkScope(f.Workspace, 1)...)
	if err != nil {
		t.Fatal(err)
	}
	f.Wrap.Context, f.Wrap.Epoch, f.Wrap.Wrap = WrapContextWorkspace, 1, w
	rs, err := vw.root.SignRoster(vw.roster)
	if err != nil {
		t.Fatal(err)
	}
	f.Roster = wire(t, rs)
	kp, err := vw.root.BuildKeyPacket(vw.roster, vw.wk1, &vw.wk0)
	if err != nil {
		t.Fatal(err)
	}
	f.KeyPacket = wire(t, kp)
	f.BoardDoc = `{"missions":[{"id":"m-00000001","status":"now","title":"Vector board"}]}`
	f.BoardNonce = hex.EncodeToString(vh("board nonce1")[:12])
	b, err := vw.dev.sealSections(vw.header, []sectionInput{{id: SectionMain, keyRef: KeyRefWorkspace, key: vw.wk1, plain: []byte(f.BoardDoc)}}, pinnedNonces("board nonce"))
	if err != nil {
		t.Fatal(err)
	}
	f.Board = wire(t, b)
	f.ReservedBoard = wire(t, newWriterBoard(t, vw.dev, vw.header, vw.wk1, vw.aud, "RESERVED-MAIN", "RESERVED-SPEND", true, pinnedNonces("reserved nonce")))
	return f
}

func TestKnownAnswerVectors(t *testing.T) {
	if os.Getenv("COMMANDEM_UPDATE_TEAMKEYS_VECTORS") == "1" {
		raw, err := json.MarshalIndent(generateVectors(t), "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("../../contract/vectors", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(vectorsPath, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Log("wrote", vectorsPath)
	}
	raw, err := os.ReadFile(vectorsPath)
	if err != nil {
		t.Fatal(err)
	}
	var f vectorFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	vw := newVectorWorld(t)
	eq := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
	var parts [][]byte
	for _, p := range f.Frame.Parts {
		b, _ := hex.DecodeString(p)
		parts = append(parts, b)
	}
	eq("frame", hex.EncodeToString(frame(parts...)), f.Frame.Framed)
	pub := vw.dev.Public()
	eq("device id", pub.ID, f.Device.ID)
	eq("device sign pub", hex.EncodeToString(pub.SignPub), f.Device.SignPub)
	eq("device enc pub", hex.EncodeToString(pub.EncPub), f.Device.EncPub)
	eq("device fingerprint", pub.Fingerprint(), f.Device.Fingerprint)
	eq("root public", hex.EncodeToString(vw.root.Public()), f.Root.Public)
	eq("root fingerprint", RootFingerprint(vw.root.Public()), f.Root.Fingerprint)
	eq("commit0", hex.EncodeToString(vw.wk0.Commit(f.Workspace, 0)), f.Keys.Commit0)
	eq("commit1", hex.EncodeToString(vw.wk1.Commit(f.Workspace, 1)), f.Keys.Commit1)

	// Wrap: open direction.
	got, err := vw.dev.UnwrapSecret(f.Wrap.Context, f.Wrap.Wrap, wkScope(f.Workspace, f.Wrap.Epoch)...)
	if err != nil {
		t.Fatalf("pinned wrap does not open: %v", err)
	}
	eq("wrap plaintext", hex.EncodeToString(got), f.Keys.WK1)

	// Roster: Ed25519 and the JSON body are deterministic, so byte exact.
	rs, err := vw.root.SignRoster(vw.roster)
	if err != nil {
		t.Fatal(err)
	}
	eq("roster signed", wire(t, rs), f.Roster)
	if _, err := VerifyRoster(unwire(t, f.Roster), vw.root.Public(), nil); err != nil {
		t.Fatalf("pinned roster: %v", err)
	}

	// Key packet: open direction, then the back link.
	p, err := VerifyKeyPacket(unwire(t, f.KeyPacket), vw.root.Public(), f.Workspace)
	if err != nil {
		t.Fatalf("pinned key packet: %v", err)
	}
	k1, err := vw.dev.OpenPacket(p)
	if err != nil {
		t.Fatal(err)
	}
	eq("packet key", hex.EncodeToString(k1.Bytes()), f.Keys.WK1)
	k0, err := OpenBackLink(p, k1)
	if err != nil {
		t.Fatal(err)
	}
	eq("back link key", hex.EncodeToString(k0.Bytes()), f.Keys.WK0)

	// Board with a pinned nonce: byte exact, and it opens.
	b, err := vw.dev.sealSections(vw.header, []sectionInput{{id: SectionMain, keyRef: KeyRefWorkspace, key: vw.wk1, plain: []byte(f.BoardDoc)}}, pinnedNonces("board nonce"))
	if err != nil {
		t.Fatal(err)
	}
	eq("board signed", wire(t, b), f.Board)
	ob, err := BoardReader{Keys: lookupOnly(vw.wk1)}.Open(unwire(t, f.Board), vw.roster)
	if err != nil {
		t.Fatalf("pinned board: %v", err)
	}
	doc, _ := ob.Section(SectionMain)
	eq("board doc", string(doc), f.BoardDoc)

	// Reserved spend section: the milestone 1 reader verifies, reads main,
	// skips spend and reports the unknown field, with no error.
	rb := unwire(t, f.ReservedBoard)
	ob, err = BoardReader{Keys: lookupOnly(vw.wk1)}.Open(rb, vw.roster)
	if err != nil {
		t.Fatalf("milestone 1 reader on the reserved vector: %v", err)
	}
	doc, _ = ob.Section(SectionMain)
	eq("reserved main", string(doc), "RESERVED-MAIN")
	if len(ob.Skipped) != 1 || ob.Skipped[0].ID != SectionSpend || len(ob.UnknownFields) != 1 {
		t.Errorf("reserved vector: skipped %+v unknown %v", ob.Skipped, ob.UnknownFields)
	}
	ob, err = BoardReader{Sections: []string{SectionMain, SectionSpend}, Keys: audienceLookup(vw.wk1, vw.aud)}.Open(rb, vw.roster)
	if err != nil {
		t.Fatal(err)
	}
	spend, _ := ob.Section(SectionSpend)
	eq("reserved spend", string(spend), "RESERVED-SPEND")
	if !bytes.Contains(raw, []byte("board_reserved_spend_section")) {
		t.Error("vector file lacks the reserved-section vector")
	}
}
