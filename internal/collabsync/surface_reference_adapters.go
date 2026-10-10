package collabsync

// These are implemented transports, not configured destinations. Catalog reads
// call only descriptor functions: no credentials, filesystem or provider probe.
// Reference status deliberately carries no Supported/Beta or live-health claim.
func collaborationNetworkReferenceAdapters() []AdapterRecord {
	return []AdapterRecord{
		{
			ID: GenericGitProvider, Label: "Generic Git", Status: AdapterReference,
			Network: true, TestOnly: false,
			Credential:   "selected Git transport; private authentication not verified by catalog",
			Conformance:  "local bare-repository controls plus reviewed outbox and typed Pull; no live private-remote certification",
			Capabilities: GitAdapterCapabilities(),
			Limitations: []string{
				"static reference only; account, configured destination and current health are not verified",
				"explicit reviewed Git CLI delivery exists; catalog selection does not perform setup or authorize delivery",
				"local Git fixtures do not certify live private-remote authentication, revocation or collaborator ACLs",
				"commits carry provenance, but Pull projects current state; Note ancestry and general concurrent-writer certification are not provided",
				"explicit polling only; no generic Git daemon watcher, forge API or provider deep links",
			},
		},
		{
			ID: WebDAVManagedFilesProvider, Label: "Managed WebDAV files", Status: AdapterReference,
			Network: true, TestOnly: false,
			Credential:   "explicit environment credential reference; availability and account ownership not verified by catalog",
			Conformance:  "local HTTPS and strong-ETag controls plus reviewed outbox and typed Pull; no live WebDAV/Nextcloud certification",
			Capabilities: WebDAVManagedFilesCapabilities(),
			Limitations: []string{
				"static reference only; account, configured destination and current health are not verified",
				"explicit reviewed WebDAV CLI delivery exists; catalog selection does not perform setup or authorize delivery",
				"one existing flat HTTPS collection of managed Markdown; no collection discovery or Nextcloud API integration",
				"local TLS fixtures do not certify live service access, private resources, server ACLs or credential revocation",
				"acknowledged ETags protect writes; arbitrary delayed reviews and concurrent local writers are not certified",
				"bounded snapshot polling, not server synchronization tokens or watchers; no immutable history or Note ancestry",
				"attachment references only; attachment files are not transferred",
			},
		},
	}
}
