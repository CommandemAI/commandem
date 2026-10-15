package contract

// PairedDevice is one entry in the read-only paired-device roster (GET
// /api/pair/devices) -- never the token hash. Relocated from the local
// `pairedDevice` struct cmd/commandem/web_chat.go's handlePairDevices
// previously declared inline.
type PairedDevice struct {
	Name     string `json:"name"`
	Created  string `json:"created"`
	LastSeen string `json:"last_seen,omitempty"`
	// Scope is this device's EFFECTIVE dispatch power ("read" or
	// "dispatch"), already normalized through deviceEffectiveScope --
	// never the raw, possibly-legacy-empty stored value.
	Scope string `json:"scope"`
}

// PairDevicesResponse is the body of GET /api/pair/devices.
type PairDevicesResponse struct {
	SchemaVersion int            `json:"schema_version"`
	Devices       []PairedDevice `json:"devices"`
}

// PairResponse is the successful POST /api/pair exchange. Scope comes from
// the owner's pairing choice; the client does not choose its own authority.
type PairResponse struct {
	Token         string `json:"token"`
	Name          string `json:"name"`
	Scope         string `json:"scope"`
	AllowDispatch bool   `json:"allow_dispatch"`
}
