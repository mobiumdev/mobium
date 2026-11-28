// MobiumDesk: the macOS app desktop.sh drives. A login (mobium / hunter2),
// a counter with a context menu, a sheet, a 40-row list and a menu command. desktop.sh builds it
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
