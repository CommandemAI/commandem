import Foundation

enum ChatCapacityError {
    // Classify only explicit provider diagnostics, never ordinary tool errors
    // or conversational mentions of a budget. Keep the original reset detail.
    static func message(_ raw: String) -> String {
        let lower = raw.lowercased()
        let credits = ["insufficient_quota", "insufficient credits", "credit balance is too low", "no credits remaining", "out of credits"]
        let limits = ["you've hit your", "usage_limit_reached", "rate_limit_exceeded", "usage limit reached", "quota exceeded"]
        if credits.contains(where: lower.contains) {
            return raw + "\nThis turn stopped because the provider has no available quota or credits. Check the provider account or switch agents, then resend your message."
        }
        if limits.contains(where: lower.contains) {
            return raw + "\nThis turn stopped at the provider's usage limit. Wait for the limit to reset or switch agents, then resend your message. Paid continuation requires available provider credits."
        }
        return raw
    }
}
