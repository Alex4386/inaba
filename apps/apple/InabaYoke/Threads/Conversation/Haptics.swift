import CoreHaptics
import InabaAPI
import UIKit

/// Plays what the open thread is felt as (Feel), all through the system's feedback generators, so the System Haptics
/// switch in Settings silences them as it does Android's touch feedback: Core Haptics plays through that switch. The
/// agent's answer coming in is a soft impact for a little text and a firmer, crisper light one for more, each as strong
/// as the text was much; a message sent a light tap; a turn done, asking or failed the system's notifications. As the
/// Android app's Haptics.kt.
@MainActor
final class Haptics {
    static let shared = Haptics()
    /// Haptic Feedback in Settings, kept on this device; off until turned on.
    nonisolated static let key = "hapticFeedback"
    /// The device can be felt at all: an iPhone, not an iPad or a Mac.
    static var available: Bool { CHHapticEngine.capabilitiesForHardware().supportsHaptics }

    private let tap = UIImpactFeedbackGenerator(style: .light)
    private let soft = UIImpactFeedbackGenerator(style: .soft)
    private let notification = UINotificationFeedbackGenerator()

    /// Readies the generators, as an open thread comes to the front, so the first tap is not late.
    func prepare() {
        soft.prepare()
        tap.prepare()
        notification.prepare()
    }

    func play(_ feel: Feel) {
        switch feel {
        // Sharpness as well as strength grows with the text: soft below the middle, light above.
        case .tick(let strength): (strength < 0.6 ? soft : tap).impactOccurred(intensity: 0.3 + 0.5 * strength)
        case .sent: tap.impactOccurred(intensity: 0.8)
        case .done: notification.notificationOccurred(.success)
        case .needsYou: notification.notificationOccurred(.warning)
        case .failed: notification.notificationOccurred(.error)
        }
        // Kept ready for the next, as the generators cool down within seconds.
        if case .tick = feel { soft.prepare() } else { notification.prepare() }
    }
}
