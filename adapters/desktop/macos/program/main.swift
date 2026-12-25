// Reel's notification program. Given one argument, a notification as base64 of JSON, it shows it, says
// on its output what became of it and ends. Started by macOS with none, it is for a press on an earlier
// notification: it opens the address that one carries.
import AppKit
import UserNotifications

struct Alert: Decodable {
    let title: String
    let body: String
    let url: String
}

func say(_ line: String) {
    print(line)
    fflush(stdout)
}

// answer is read by Reel: "shown", "denied" or "failed: " and why. "asks" before it says that macOS put
// its question to the person.
func answer(_ line: String) {
    say(line)
    DispatchQueue.main.async { NSApp.terminate(nil) }
}

final class Program: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
    // Before the launch ends, or the press that started the program is not delivered.
    func applicationWillFinishLaunching(_ notification: Notification) {
        UNUserNotificationCenter.current().delegate = self
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        let asked = CommandLine.arguments.dropFirst().first
            .flatMap { Data(base64Encoded: $0) }
            .flatMap { try? JSONDecoder().decode(Alert.self, from: $0) }
        // No press comes for ever.
        end(after: asked == nil ? 10 : 25)
        guard let asked else { return }
        UNUserNotificationCenter.current().getNotificationSettings { settings in
            DispatchQueue.main.async {
                guard settings.authorizationStatus == .notDetermined else { return self.show(asked) }
                // macOS takes its question off the screen when the program that asked ends: it stays for
                // somebody who is away.
                self.end(after: 600)
                say("asks")
                // A program installed a moment ago has no icon in that question yet: have it drawn first.
                _ = NSWorkspace.shared.icon(forFile: Bundle.main.bundlePath).tiffRepresentation
                DispatchQueue.main.asyncAfter(deadline: .now() + 2) { self.show(asked) }
            }
        }
    }

    var ending: DispatchWorkItem?

    // Only the last limit given holds.
    func end(after seconds: Double) {
        ending?.cancel()
        let item = DispatchWorkItem { NSApp.terminate(nil) }
        ending = item
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds, execute: item)
    }

    func show(_ alert: Alert) {
        let center = UNUserNotificationCenter.current()
        center.requestAuthorization(options: [.alert, .sound]) { granted, error in
            // The code of "notifications are not allowed for this application".
            if !granted, error == nil || (error as NSError?)?.code == 1 { return answer("denied") }
            if let error { return answer("failed: \(error.localizedDescription)") }
            let content = UNMutableNotificationContent()
            content.title = alert.title
            content.body = alert.body
            content.sound = .default
            content.userInfo = ["url": alert.url]
            center.add(UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil)) { error in
                answer(error.map { "failed: \($0.localizedDescription)" } ?? "shown")
            }
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler present: @escaping (UNNotificationPresentationOptions) -> Void) {
        present([.banner, .sound, .list])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler done: @escaping () -> Void) {
        if response.actionIdentifier == UNNotificationDefaultActionIdentifier,
           let address = response.notification.request.content.userInfo["url"] as? String, let url = local(address) {
            NSWorkspace.shared.open(url)
        }
        done()
        DispatchQueue.main.async { NSApp.terminate(nil) }
    }
}

let program = Program()
NSApplication.shared.delegate = program
NSApplication.shared.setActivationPolicy(.accessory)
NSApplication.shared.run()
