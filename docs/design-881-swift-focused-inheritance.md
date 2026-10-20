---
mission_id: m-3a62ba02
---

# Select inherited XCTest cases in the focused commit hook

M875 source review found that the commit hook's direct `: XCTestCase`
pattern does not select changed tests inheriting `ProjectPaneFindFixture`.
The hook can therefore finish green while omitting a changed test class.
This is a separate hook unit; M875 product source and its integration freeze
remain unchanged.

Before treatment, the exact unchanged hook passed direct-class, smoke and
unrelated/cycle exclusion controls. A fake Swift receiver then observed the
actual hook build/test arguments: a selected direct bad case propagated exit
23, while omitted indirect own-file and stem-matched bad cases incorrectly
returned zero. The same exact class-set observer also rejected a real prefix
false positive: `XCTestCaseLike` was accepted as `XCTestCase`. Private evidence
is in `codex-swift-hook-inheritance-20261020`; no compiler or native tests ran.

The treatment builds one class ancestry index from the existing test roots.
It follows the first inherited type transitively within a test-target
directory, matching exact `XCTestCase` or `XCTest.XCTestCase` roots. Protocol
conformance suffixes do not interrupt ancestry. Own-file and source-stem rules
still select only declarations in their matching files; ancestry lookup does
not add unrelated ancestors or descendants. Unknown parents, ambiguous names
and unreachable cycles stay excluded, with a traversal bound.

The scanner handles ordinary class declarations across line breaks, generic
headers, comments and ordinary quoted/triple-quoted strings without introducing
a new runtime dependency.
It is a static selector, not a Swift type checker: conditional compilation,
type aliases, macro-generated classes, raw-string edge syntax and arbitrary
qualified external/nested ancestor resolution remain outside its contract.
Changing a base fixture does not automatically select all its descendants;
the existing own-file rule remains unchanged. The unchanged package/test build
remains the compiler gate. The implementation must not alter smoke classes,
stem stripping, fixed jobs arguments, filter dispatch or the full-suite escape
hatch.

One focused E2E test file will run the same frozen selection and fake-receiver
observers against the candidate. It includes exact direct/smoke controls,
cross-file multi-hop inheritance with protocols, unrelated and cyclic graphs,
an exact-token decoy, and a deliberately broad selector rejected by the same
observer. Focused Go runs use nice 10 and two jobs; existing fast hook controls
also run without their real-Swift discrimination method. No native or full Go
suite is authorized by this design.

Success requires unchanged-hook semantic RED, matching fake-only GREEN, real
argument/selection delivery, bounded natural child closure, unchanged original
reader prerequisites, and a separate cherry-pickable commit after normal
gates. There is no current product, install, full-suite or historical hook
coverage claim. Existing root product acceptance uses its own explicit tests;
this hook treatment is not adopted there during that frozen run.

The matching candidate passed all eight original private fake cases. The focused
Go run then passed 18 terminal test nodes (16 substantive leaf outcomes), with
zero failures/skips and natural owned-group closure in 24.662 seconds. It ran
five new top-level methods and five existing fast hook controls; the existing
real-Swift discrimination method was excluded. Standard E2E setup compiled its
temporary Go CLI but selected cases did not execute it. A separate read-only
dry run over the actual M875 source selected exactly Mounted, DraftContinuity,
IsolatedHostKey and the three smoke classes, with unchanged input hashes. These
are selection/dispatch proofs, not native test results or a speed benchmark.
