package privacygate

import "sync/atomic"

// Seam says where this process's chat input comes from. It is declared once,
// by the entry point that owns the input, and defaults to SeamOther: a web or
// HTTP handler, the unix-v1 shared-session transport, a library caller, or any
// process that never said. Nothing is inferred from a turn.
//
// An acknowledgement is the owner's action, so it is accepted only where the
// owner's client is the one writing the input:
//   - a privacy_ack line (one refused occurrence, bound to its exact text)
//     needs SeamStdio or SeamTerminal: the Mac app or a terminal on the chat
//     process's own stdin;
//   - the chat verb's legacy process-scope ack (--privacy-ack,
//     COMMANDEM_CHAT_PRIVACY_ACK; Request.ProcessAck) needs SeamTerminal, and
//     covers one refused request (see processAck).
//
// Like authorship this is a declaration by a cooperating entry point, not
// authentication of same-UID software: any local process can spawn
// `commandem chat` on a pipe and write an ack line. Agent runs and plugins
// are refused separately (AgentProcess).
type Seam int32

const (
	SeamOther    Seam = iota // not the owner's own stdio; no acknowledgement
	SeamStdio                // the chat process's own stdin, a pipe (the app)
	SeamTerminal             // the chat process's own stdin, a terminal
)

var inputSeam atomic.Int32

// SetInputSeam declares the seam for this process (the chat verb, and tests).
func SetInputSeam(s Seam) { inputSeam.Store(int32(s)) }

// InputSeam returns the declared seam.
func InputSeam() Seam { return Seam(inputSeam.Load()) }

func ownerStdio() bool    { s := InputSeam(); return s == SeamStdio || s == SeamTerminal }
func ownerTerminal() bool { return InputSeam() == SeamTerminal }
