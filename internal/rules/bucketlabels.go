package rules

// BucketLabel is how a bucket is named and drawn: Short for a chip, Long
// where there is room, Icon an SF Symbol name. The bucket VALUE on the wire
// ("attention") never changes; only these words do. The same table lives in
// contract/vocab.json (bucket_labels) and is asserted on both sides.
type BucketLabel struct {
	Short string
	Long  string
	Icon  string
}

// BucketLabels maps a wire bucket to its label. The quiet bucket has no chip.
var BucketLabels = map[string]BucketLabel{
	BucketAttention: {Short: "Waiting", Long: "Waiting on you", Icon: "exclamationmark.bubble.fill"},
	BucketActive:    {Short: "Active", Long: "Active", Icon: "waveform"},
}
