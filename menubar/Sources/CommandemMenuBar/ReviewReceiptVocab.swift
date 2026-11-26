enum ReadyRedKindVocab: String, CaseIterable {
    case behavioral
    case compileOnly = "compile_only"
    case none
}

enum ReviewCheckQualityVocab: String, CaseIterable {
    case behavioralRed = "behavioral_red"
    case compileOnlyRed = "compile_only_red"
    case noCheck = "no_check"
}
