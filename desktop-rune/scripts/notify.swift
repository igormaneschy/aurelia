import AppKit
import Foundation

final class NotificationDelegate: NSObject, NSUserNotificationCenterDelegate {
    private let chatId: String
    private let focusFile: String

    init(chatId: String, focusFile: String) {
        self.chatId = chatId
        self.focusFile = focusFile
    }

    func userNotificationCenter(_ center: NSUserNotificationCenter, shouldPresent notification: NSUserNotification) -> Bool {
        true
    }

    func userNotificationCenter(_ center: NSUserNotificationCenter, didActivate notification: NSUserNotification) {
        if !focusFile.isEmpty, let data = chatId.data(using: .utf8) {
            let url = URL(fileURLWithPath: focusFile)
            try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try? data.write(to: url, options: .atomic)
        }
        let apps = NSRunningApplication.runningApplications(withBundleIdentifier: "com.aurelia.desktop")
        if let app = apps.first {
            app.activate(options: [.activateAllWindows])
        } else {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/usr/bin/open")
            process.arguments = ["-b", "com.aurelia.desktop"]
            try? process.run()
        }
        exit(0)
    }
}

let arguments = CommandLine.arguments
guard arguments.count >= 5 else {
    fputs("usage: aurelia-rune-notify <chat_id> <title> <body> <focus_file>\n", stderr)
    exit(2)
}
let chatId = arguments[1]
let title = arguments[2]
let body = arguments[3]
let focusFile = arguments[4]
let delegate = NotificationDelegate(chatId: chatId, focusFile: focusFile)
let center = NSUserNotificationCenter.default
center.delegate = delegate
let notification = NSUserNotification()
notification.identifier = "aurelia-chat-\(chatId)-\(UUID().uuidString)"
notification.title = title
notification.informativeText = body
center.deliver(notification)
DispatchQueue.main.asyncAfter(deadline: .now() + 600) {
    exit(0)
}
RunLoop.main.run()
