package journal

import "context"

// RunPrivacyReader is supplied by the consumer; journal deliberately does not
// import agents. The bool says the run was found, not that privacy was inferred.
type RunPrivacyReader func(runID string) (privacy string, found bool)

// SubjectAdmissionFromRunPrivacy accepts only explicit standard retention from
// the bound producer reader. Empty/legacy/unknown metadata is never upgraded.
func SubjectAdmissionFromRunPrivacy(read RunPrivacyReader) SubjectAdmission {
	return func(ctx context.Context, s Subject) (SubjectPrivacy, error) {
		if err := ctx.Err(); err != nil {
			return SubjectPrivacyUnknown, err
		}
		if read == nil || s.Run == "" {
			return SubjectPrivacyUnknown, nil
		}
		privacy, found := read(s.Run)
		if err := ctx.Err(); err != nil {
			return SubjectPrivacyUnknown, err
		}
		if !found {
			return SubjectPrivacyUnknown, nil
		}
		switch privacy {
		case "standard":
			return SubjectPersistent, nil
		case "incognito", "strict":
			return SubjectPrivate, nil
		default:
			return SubjectPrivacyUnknown, nil
		}
	}
}
