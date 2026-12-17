// MobiumDesk: the macOS app desktop.sh drives. A login (mobium / hunter2),
// a counter with a context menu, a file to open with a double click and to drag
// into a tray, a tip shown on hover, a sheet, a 40-row list and a menu command. desktop.sh builds it
// with swiftc; it needs no Xcode project.
import SwiftUI

@main
struct MobiumDesk: App {
    @State private var count = 0
    var body: some Scene {
        WindowGroup("MobiumDesk") {
            Root(count: $count)
                .frame(minWidth: 480, minHeight: 420)
        }
        .commands {
            CommandMenu("Probe") {
                Button("Reset Counter") { count = 0 }.keyboardShortcut("r", modifiers: [.command, .shift])
            }
        }
    }
}

struct Root: View {
    @Binding var count: Int
    @State private var user = ""
    @State private var pass = ""
    @State private var status = "Signed out"
    @State private var showSheet = false
    @State private var opened = 0
    @State private var dropped = 0
    @State private var tip = false
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            TextField("Username", text: $user).accessibilityIdentifier("username")
            SecureField("Password", text: $pass).accessibilityIdentifier("password")
            Button("Sign In") {
                status = (user == "mobium" && pass == "hunter2") ? "Signed in as \(user)" : "Wrong username or password"
            }.accessibilityIdentifier("signin")
            Text(status).accessibilityIdentifier("status")
            Button("Show Sheet") { showSheet = true }.accessibilityIdentifier("show-sheet")
            HStack {
                Button("Increment") { count += 1 }.accessibilityIdentifier("increment")
                    .contextMenu {
                        Button("Add Ten") { count += 10 }.accessibilityIdentifier("add-ten")
                    }
                Text("Count: \(count)").accessibilityIdentifier("count")
            }
            HStack(spacing: 16) {
                Text("Notes.txt").accessibilityIdentifier("file")
                    .padding(6).background(.blue.opacity(0.15), in: .rect(cornerRadius: 6))
                    .onTapGesture(count: 2) { opened += 1 }
                    .draggable("Notes.txt")
                Text("Tray").accessibilityIdentifier("tray")
                    .padding(6).frame(width: 110).background(.green.opacity(0.15), in: .rect(cornerRadius: 6))
                    .dropDestination(for: String.self) { items, _ in dropped += items.count; return true }
                Text("Opened: \(opened)").accessibilityIdentifier("opened")
                Text("Dropped: \(dropped)").accessibilityIdentifier("dropped")
                Text("Help").accessibilityIdentifier("help").onHover { tip = $0 }
                if tip { Text("Drag the file into the tray").accessibilityIdentifier("tip") }
            }
            List(1...40, id: \.self) { i in
                Text("Row \(i)").accessibilityIdentifier("row-\(i)")
            }.accessibilityIdentifier("rows")
        }
        .padding()
        .sheet(isPresented: $showSheet) {
            VStack(spacing: 12) {
                Text("A sheet").accessibilityIdentifier("sheet-title")
                Button("Dismiss") { showSheet = false }.accessibilityIdentifier("dismiss")
            }.padding(40)
        }
    }
}
