package agents

import (
	"errors"
	"fmt"
	"testing"
)

func TestCodexAdmissionFailureRetainsCapacityAndRPCCause(t *testing.T) {
	original := &codexRPCRejection{message: "Codex turn/start: server_overloaded"}
	failure := codexAdmissionFailure(codexTurnRejected, "", original)
	exhausted := fmt.Errorf("%w (gave up after 2 reconnect attempts)", failure)
	var admission *codexTurnAdmissionFailure
	var capacity *CapacityError
	var rejection *codexRPCRejection
	if !errors.As(exhausted, &admission) || admission.state != codexTurnRejected {
		t.Fatal("rejected admission evidence lost")
	}
	if !errors.As(exhausted, &capacity) || capacity.Provider != "codex" {
		t.Fatal("capacity type lost")
	}
	if !errors.As(exhausted, &rejection) || rejection != original {
		t.Fatal("original trustworthy RPC response lost")
	}
	if !errors.Is(exhausted, original) {
		t.Fatal("original cause identity lost")
	}
	if failure.Error() != original.Error() {
		t.Fatal("visible diagnostic changed")
	}
}

func TestCodexAdmissionFailureNeverReclassifiesQuotaOrBusy(t *testing.T) {
	for _, cause := range []error{
		&QuotaExhaustedError{Provider: "codex", Detail: "quota exhausted; diagnostic mentions server_overloaded"},
		&ErrBusy{},
		errors.New("Codex turn/start: authentication invalid"),
	} {
		failure := codexAdmissionFailure(codexTurnRejected, "", cause)
		var capacity *CapacityError
		if errors.As(failure, &capacity) {
			t.Fatalf("non-capacity cause reclassified: %T", cause)
		}
		if !errors.Is(failure, cause) {
			t.Fatal("noncapacity cause identity lost")
		}
	}
}

// The raw diagnostic uses two existing marker vocabularies. Quota wins;
// preserving a preclassified quota alone is insufficient for real RPC errors.
func TestCodexAdmissionFailureRawQuotaPrecedesCapacity(t *testing.T) {
	original := &codexRPCRejection{message: "Codex turn/start: " + capacityAdmissionMixedQuotaDiagnostic}
	failure := codexAdmissionFailure(codexTurnRejected, "", original)
	var quota *QuotaExhaustedError
	var capacity *CapacityError
	var rejection *codexRPCRejection
	if !errors.As(failure, &quota) || quota.Provider != "codex" {
		t.Fatal("raw quota type lost or overridden by capacity")
	}
	if errors.As(failure, &capacity) {
		t.Fatal("quota admission failure classified as capacity")
	}
	if !errors.As(failure, &rejection) || rejection != original || !errors.Is(failure, original) {
		t.Fatal("original matching RPC error cause lost")
	}
}
