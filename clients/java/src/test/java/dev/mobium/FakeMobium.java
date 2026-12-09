package dev.mobium;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * A stand-in for {@code mobium pipe}, so the connection's failure paths -- a
 * daemon that hangs, one that exits mid-call, one that refuses the handshake,
 * stdout carrying lines that are not the answer -- are exercised against a
 * real subprocess with no device. It speaks through the client's own
 * {@link Json}, which the tests above check separately.
 *
 * <p>{@code MOBIUM_FAKE} picks the behavior:
 * <ul>
 * <li>{@code ok} answers every call, first writing a notification, a line that
 * is not JSON, a line whose {@code \\u} escape is not hex, and a reply to
 * another id, all of which must be skipped. Tool {@code slow} answers after
 * 300ms.
 * <li>{@code hang} answers the handshake and never a tool call.
 * <li>{@code exit} answers the handshake and exits with status 3 on the first
 * tool call.
 * <li>{@code mute} never answers anything, the handshake included.
 * <li>{@code noid} answers {@code app_map} as mobium answers a line it cannot
 * parse -- an error with no id -- and every other call normally.
 * <li>{@code refuse} answers the handshake with a protocol error, then waits
 * for stdin to close as a real daemon would.
 * </ul>
 * In every mode that answers, {@code app_download} answers with a listing or
 * a file's content as the daemon does, besides the echo, and {@code app_map}
 * with {@code diff} answers with a diff: {@code first} the first time, then
 * one added and one changed element.
 * {@code MOBIUM_FAKE_NOTIFYLOG}, when set, has each notification's method
 * appended.
 * {@code MOBIUM_FAKE_PIDFILE}, when set, receives this process's id, so a test
 * can tell whether it was left running.
 */
final class FakeMobium {

    private FakeMobium() {}

    /** How many diffing maps have been answered, so the first can say so. */
    private static int maps;

    public static void main(String[] args) throws Exception {
        String mode = System.getenv().getOrDefault("MOBIUM_FAKE", "ok");
        String pidFile = System.getenv("MOBIUM_FAKE_PIDFILE");
        if (pidFile != null && !pidFile.isEmpty()) {
            Files.writeString(Path.of(pidFile), Long.toString(ProcessHandle.current().pid()));
        }
        String notifyLog = System.getenv("MOBIUM_FAKE_NOTIFYLOG");
        if (notifyLog != null && !notifyLog.isEmpty()) {
            String session = System.getenv().getOrDefault("MOBIUM_SESSION", "");
            Files.writeString(Path.of(notifyLog), "session=" + session + "\n",
                    java.nio.file.StandardOpenOption.CREATE, java.nio.file.StandardOpenOption.APPEND);
        }
        BufferedReader in = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        PrintStream out = new PrintStream(System.out, true, StandardCharsets.UTF_8);

        String line;
        while ((line = in.readLine()) != null) {
            Map<String, Object> msg = Json.asObject(Json.parse(line));
            Object id = msg.get("id");
            if (id == null) { // a notification
                String log = System.getenv("MOBIUM_FAKE_NOTIFYLOG");
                if (log != null && !log.isEmpty() && msg.get("method") != null) {
                    Files.writeString(Path.of(log), Json.str(msg, "method") + "\n",
                            java.nio.file.StandardOpenOption.CREATE, java.nio.file.StandardOpenOption.APPEND);
                }
                continue;
            }
            String method = Json.str(msg, "method");

            if (mode.equals("mute")) continue;
            if (method.equals("initialize")) {
                if (mode.equals("refuse")) {
                    out.println("{\"jsonrpc\":\"2.0\",\"id\":" + id
                            + ",\"error\":{\"code\":-32602,\"message\":\"unsupported protocol version\"}}");
                } else {
                    reply(out, id, Map.of());
                }
                continue;
            }
            if (mode.equals("hang")) continue;
            if (mode.equals("exit")) System.exit(3);

            Map<String, Object> params = Json.asObject(msg.get("params"));
            String name = Json.str(params, "name");
            Object arguments = params.get("arguments");
            if (name.equals("slow")) Thread.sleep(300);
            if (name.equals("app_session")) {
                // Answers as the daemon does: start names the device it got,
                // and echoes the platform and app it was asked for.
                Map<String, Object> a = Json.asObject(arguments);
                String action = Json.str(a, "action");
                Map<String, Object> view = new LinkedHashMap<>();
                view.put("action", action.isEmpty() ? "status" : action);
                if (action.equals("start")) {
                    String platform = Json.str(a, "platform").isEmpty() ? "android" : Json.str(a, "platform");
                    view.put("device", "fake-device");
                    view.put("platform", platform);
                    view.put("driver", platform.equals("ios") ? "wda" : "uiautomator2");
                    view.put("app", Json.str(a, "app"));
                } else if (action.equals("end")) {
                    view.put("device", Json.str(a, "device"));
                    view.put("ended", true);
                    if (mode.equals("discards")) view.put("discarded", List.of("the screen recording"));
                }
                view.put("sessions", List.of());
                reply(out, id, Map.of("content", List.of(Map.of("type", "text", "text", "session")), "structuredContent", view));
                continue;
            }
            if (mode.equals("noid") && name.equals("app_map")) {
                out.println("{\"jsonrpc\":\"2.0\",\"error\":{\"code\":-32700,\"message\":\"Parse error\","
                        + "\"data\":\"invalid character 'N' looking for beginning of value\"}}");
                continue;
            }

            out.println("{\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{}}");
            out.println("progress: this line is not JSON");
            out.println("{\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{\"text\":\"\\uzzzz\"}}");
            reply(out, ((Long) id) + 1000, Map.of("wrong", true));
            if (name.equals("app_screenshot")) {
                // The image is the arguments sent, so a test reads back the
                // size it asked for; with a path, the file holds them too.
                Map<String, Object> shotArgs = new java.util.TreeMap<>(Json.asObject(arguments));
                byte[] sent = Json.write(shotArgs).getBytes(StandardCharsets.UTF_8);
                Object path = shotArgs.get("path");
                if (path != null) {
                    Files.write(Path.of(path.toString()), sent);
                    reply(out, id, Map.of("content", List.of(Map.of("type", "text", "text", "saved"))));
                } else {
                    reply(out, id, Map.of("content", List.of(Map.of("type", "image", "mimeType", "image/png",
                            "data", java.util.Base64.getEncoder().encodeToString(sent)))));
                }
                continue;
            }
            Map<String, Object> structured = new LinkedHashMap<>();
            structured.put("tool", name);
            structured.put("echo", arguments);
            if (name.equals("app_install") || name.equals("app_notifications") || name.equals("app_launch")) {
                // The arguments sent, where the method reads its answer: the
                // path and the one notification's package.
                String sent = Json.write(arguments);
                structured.put("path", sent);
                structured.put("notifications", List.of(Map.of("package", sent, "key", "k")));
            }
            if (name.equals("app_download")) {
                // Answers as the daemon does: no name lists the folder, a
                // name with no path carries the file, base64, and an empty
                // file carries no data at all.
                Map<String, Object> a = Json.asObject(arguments);
                String file = Json.str(a, "name");
                if (file.isEmpty()) {
                    structured.put("files", List.of(Map.of("name", "report.pdf", "bytes", 5, "modified", "2026-09-29T10:00:00Z")));
                } else if (Json.str(a, "path").isEmpty()) {
                    byte[] raw = ("file " + file).getBytes(StandardCharsets.UTF_8);
                    structured.put("bytes", file.equals("empty") ? 0 : raw.length);
                    if (!file.equals("empty")) structured.put("data", java.util.Base64.getEncoder().encodeToString(raw));
                }
            }
            if (name.equals("app_map") && Boolean.TRUE.equals(Json.asObject(arguments).get("diff"))) {
                // Answers as the daemon does: the first diff of a device has
                // nothing to compare with, and a later one names what changed.
                Map<String, Object> diff = new LinkedHashMap<>();
                Map<String, Object> before = Map.of("ref", "@e1", "label", "Wi-Fi", "checked", false);
                Map<String, Object> after = Map.of("ref", "@e2", "label", "Wi-Fi", "checked", true);
                if (maps++ == 0) {
                    diff.put("first", true);
                    diff.put("added", List.of());
                    diff.put("changed", List.of());
                } else {
                    diff.put("since", "2026-09-29T10:00:00Z");
                    diff.put("added", List.of(Map.of("ref", "@e3", "label", "Connected")));
                    diff.put("changed", List.of(Map.of("before", before, "after", after, "what", List.of("checked"))));
                }
                diff.put("removed", List.of());
                structured.put("elements", List.of(after));
                structured.put("context", "NATIVE_APP");
                structured.put("device", "fake-device");
                structured.put("diff", diff);
            }
            reply(out, id, Map.of(
                    "content", List.of(Map.of("type", "text", "text", "ok " + name)),
                    "structuredContent", structured));
        }
    }

    private static void reply(PrintStream out, Object id, Map<String, Object> result) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("jsonrpc", "2.0");
        m.put("id", id);
        m.put("result", result);
        out.println(Json.write(m));
    }
}
