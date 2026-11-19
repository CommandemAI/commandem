import SwiftUI

/// The warning shown beside an account that is signed in as the same account as
/// another named account of its provider. Text comes from Go's `owner_step`.
struct SameAccountNoticeView: View {
    let text: String

    var body: some View {
        HStack(alignment: .top, spacing: 6) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            Text(text).font(.caption).fixedSize(horizontal: false, vertical: true)
        }
        .padding(8)
        .background(RoundedRectangle(cornerRadius: 6).fill(Color.orange.opacity(0.12)))
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("provider.account.same-account")
    }
}
