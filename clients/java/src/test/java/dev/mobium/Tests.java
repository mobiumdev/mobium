package dev.mobium;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;

/**
 * The Java client's tests, with no test framework.
 *
 * <p>JUnit would be a test-scope dependency and therefore harmless to
 * consumers, but the build's enforcer allows no dependency at all, and a main
 * method needs none. The Maven build runs this in its {@code test} phase.
 *
 * <p>Run with: {@code ./mvnw test} from clients/java, or {@code make java}.
 */
public final class Tests {

    private static int checks;
    private static int failures;

    public static void main(String[] args) {
        jsonRoundTripsStrings();
        jsonEscapesControlCharacters();
        jsonKeepsNonAsciiIntact();
        jsonReadsIntegersAsIntegers();
        jsonRejectsMalformedInput();
        jsonParsesTheShapesTheWireUses();
        elementReadsAToolResult();
        boundsComputeTheirCenter();
        waitForBuildsItsArguments();
        findBinaryRejectsSomethingThatIsNotOne();
        ReleaseTests.run(Tests::eq, Tests::yes);
        findBinaryTakesAPathWithoutItsSuffix();
        pathSearchSkipsRelativeDirectories();
        everyErrorCodeHasItsException();
        try {
            closeDetaches();
        } catch (java.io.IOException e) {
            throw new java.io.UncheckedIOException(e);
        }
        aToolFailureKeepsCodeRemedyAndDetails();
        anUnknownOrMissingCodeIsTheBaseException();
        jsonRefusesNestingThatWouldOverflowTheStack();
        jsonNumbersFollowTheGrammar();
        jsonEscapesAreExact();
        jsonIntegerRefusesWhatDoesNotFit();
        jsonWritesNoNumberJsonCannotCarry();
        callTimeoutMustBePositive();

        // The connection, against FakeMobium standing in for mobium.
        itSkipsWhatIsNotTheAnswer();
        concurrentCallsAreSerialized();
        aNullArgumentIsRefusedBeforeItIsSent();
        aTimedOutCallEndsTheConnection();
        anExitMidCallIsReportedWithItsStatus();
        aFailedHandshakeLeavesNoProcess();
        closeIsIdempotentAndEndsAWaitingCall();
        anAnswerWithNoIdFailsTheCallInFlight();
        startOpensTheSessionAndQuitEndsIt();
        launchInstallAndNotificationsSendTheirOptions();
        quitWarnsAboutWhatItDiscarded();
        filesSendTheirArgumentsAndDecodeTheAnswer();
        mapDiffSendsDiffAndReturnsTheDiff();

        System.out.printf("%n%d checks, %d failed%n", checks, failures);
        if (failures > 0) System.exit(1);
    }

    // -- the JSON layer, which is the only hand-written parsing here -------

    static void jsonRoundTripsStrings() {
        for (String s : List.of("", "plain", "with \"quotes\"", "back\\slash",
                                "new\nline", "tab\there", "emoji 🐛")) {
            Object back = Json.parse(Json.write(Map.of("k", s))) ;
            eq("round trip " + describe(s), s, Json.str(Json.asObject(back), "k"));
        }
    }

    static void jsonEscapesControlCharacters() {
        // A raw control character in a JSON string is invalid, and mobium's
        // own error messages can carry one.
        String written = Json.write(Map.of("k", "a\u0001b"));
        yes("control character escaped", written.contains("\\u0001"));
        eq("control character survives", "a\u0001b",
                Json.str(Json.asObject(Json.parse(written)), "k"));
    }

    static void jsonKeepsNonAsciiIntact() {
        // Android's own Settings has a non-breaking hyphen in "Wi‑Fi", and a
        // locator containing one must survive unchanged or it matches nothing.
        String wifi = "text=Wi\u2011Fi";
        eq("non-breaking hyphen", wifi,
                Json.str(Json.asObject(Json.parse(Json.write(Map.of("k", wifi)))), "k"));
        // And it must arrive as \u2011 or literal UTF-8, either of which parses.
        eq("escaped form parses", wifi,
                Json.str(Json.asObject(Json.parse("{\"k\":\"text=Wi\\u2011Fi\"}")), "k"));
    }

    static void jsonReadsIntegersAsIntegers() {
        // A coordinate that arrives as 540.0 prints wrongly and compares
        // wrongly. Whole numbers must stay whole.
        Map<String, Object> m = Json.asObject(Json.parse("{\"x\":540,\"y\":-12,\"s\":1.5}"));
        eq("integer stays integer", 540, Json.integer(m, "x"));
        eq("negative integer", -12, Json.integer(m, "y"));
        yes("integer is not floating point", m.get("x") instanceof Long);
        yes("real number is floating point", m.get("s") instanceof Double);
    }

    static void jsonRejectsMalformedInput() {
        for (String bad : List.of("{", "{\"a\"}", "[1,]", "tru", "{\"a\":1}x", "", "\"unterminated")) {
            boolean threw = false;
            try { Json.parse(bad); } catch (MobiumException e) { threw = true; }
            yes("rejects " + describe(bad), threw);
        }
    }

    static void jsonParsesTheShapesTheWireUses() {
        String wire = "{\"elements\":[{\"ref\":\"@e1\",\"label\":\"Sign in\",\"role\":\"button\","
                + "\"locator\":{\"kind\":\"text\",\"value\":\"Sign in\",\"exact\":true},"
                + "\"bounds\":{\"x1\":100,\"y1\":200,\"x2\":300,\"y2\":280}}],"
                + "\"context\":\"NATIVE_APP\",\"device\":\"emulator-5554\"}";
        Map<String, Object> m = Json.asObject(Json.parse(wire));
        List<Object> els = Json.asArray(m.get("elements"));
        eq("one element", 1, els.size());
        Element e = Element.from(Json.asObject(els.get(0)));
        eq("ref", "@e1", e.ref());
        eq("locator", "text=Sign in", e.locator());
        eq("bounds", "[100,200][300,280]", e.bounds().toString());
        // The whole locator, when the daemon sends it (CHALLENGES 480).
        Element s = Element.from(Json.asObject(Json.parse("{\"ref\":\"@e4\",\"locator\":{\"kind\":\"role\","
                + "\"value\":\"slider\",\"string\":\"role=slider within label=Font Scaling\"}}")));
        eq("whole locator", "role=slider within label=Font Scaling", s.locator());
    }

    // -- the shapes ---------------------------------------------------------

    static void elementReadsAToolResult() {
        Element e = Element.from(Json.asObject(Json.parse(
                "{\"ref\":\"@e3\",\"label\":\"Go\",\"bounds\":{\"x1\":0,\"y1\":0,\"x2\":10,\"y2\":10}}")));
        eq("no role is empty, not null", "", e.role());
        eq("no locator is empty, not null", "", e.locator());
        eq("no context is empty, not null", "", e.context());
        eq("toString without a role", "@e3 Go", e.toString());
        yes("no checked state is null, not false", e.checked() == null);
        Element box = Element.from(Json.asObject(Json.parse("{\"ref\":\"@e4\",\"role\":\"checkbox\",\"checked\":true}")));
        eq("a checkbox carries its state", Boolean.TRUE, box.checked());
        Element off = Element.from(Json.asObject(Json.parse("{\"ref\":\"@e5\",\"role\":\"switch\",\"checked\":false}")));
        eq("an unchecked switch is false, not null", Boolean.FALSE, off.checked());
        Element add = Element.from(Json.asObject(Json.parse("{\"ref\":\"@e6\",\"role\":\"button\",\"disabled\":true}")));
        yes("a disabled button says so", add.disabled());
        yes("anything else is not disabled", !e.disabled());
    }

    static void boundsComputeTheirCenter() {
        Bounds b = new Bounds(100, 200, 300, 280);
        eq("center x", 200, b.centerX());
        eq("center y", 240, b.centerY());
        eq("width", 200, b.width());
        eq("height", 80, b.height());
    }

    static void waitForBuildsItsArguments() {
        Map<String, Object> a = WaitFor.visible().args("@e1");
        eq("default condition", "visible", a.get("condition"));
        yes("no timeout unless asked", !a.containsKey("timeout_ms"));
        yes("no text unless asked", !a.containsKey("text"));

        Map<String, Object> b = WaitFor.text("Sent")
                .timeout(java.time.Duration.ofSeconds(30)).args("@e4");
        eq("text condition", "text", b.get("condition"));
        eq("expected text", "Sent", b.get("text"));
        eq("timeout in milliseconds", 30000L, b.get("timeout_ms"));

        Map<String, Object> c = WaitFor.value("").args("@e2");
        eq("value condition", "value", c.get("condition"));
        eq("an empty value is sent", "", c.get("text"));
        eq("checked condition", "checked", WaitFor.checked().args("@e2").get("condition"));
        eq("focused condition", "focused", WaitFor.focused().args("@e2").get("condition"));
    }

    static void findBinaryRejectsSomethingThatIsNotOne() {
        boolean threw = false;
        try {
            Path dir = Files.createTempDirectory("mobium-test");
            Connection.findBinary(dir.resolve("not-here").toString());
        } catch (MobiumException e) {
            threw = true;
        } catch (Exception e) {
            throw new AssertionError(e);
        }
        yes("a path with no binary at it is refused", threw);
    }

    static void findBinaryTakesAPathWithoutItsSuffix() {
        // Written without .exe, a path names mobium.exe on Windows, as it
        // would for the shell; everywhere else, the file as written.
        try {
            Path dir = Files.createTempDirectory("mobium-test");
            boolean windows = System.getProperty("os.name", "").startsWith("Windows");
            Path planted = dir.resolve(windows ? "mobium.exe" : "mobium");
            Files.write(planted, "#!/bin/sh\nexit 99\n".getBytes(StandardCharsets.UTF_8));
            planted.toFile().setExecutable(true);
            eq("a path without .exe", planted.toString(), Connection.findBinary(dir.resolve("mobium").toString()));
        } catch (IOException e) {
            throw new AssertionError(e);
        }
    }

    static void pathSearchSkipsRelativeDirectories() {
        // A relative PATH entry is the current directory by another name,
        // and anything could have been planted there. Java cannot change its
        // own working directory, so the entry is made relative to it instead.
        try {
            Path dir = Files.createTempDirectory("mobium-test");
            Path planted = dir.resolve("mobium");
            Files.writeString(planted, "#!/bin/sh\nexit 99\n");
            planted.toFile().setExecutable(true);
            String relative = java.nio.file.Paths.get("").toAbsolutePath().relativize(dir).toString();
            eq("a relative PATH entry is not searched", null, Connection.searchPath(relative, "mobium"));
            eq("nor is an empty one", null, Connection.searchPath("", "mobium"));
            // The positive control: the same file, by its absolute directory.
            eq("an absolute PATH entry is", planted.toString(), Connection.searchPath(dir.toString(), "mobium"));
        } catch (java.io.IOException e) {
            throw new AssertionError(e);
        }
    }

    // -- error codes: docs/guides/cli.md -------------------------------------

    static final String[] CODES = {"no_device", "device_not_ready", "toolchain_missing",
        "no_such_element", "ambiguous_locator", "element_not_reachable", "no_such_context",
        "no_such_alert", "unsupported", "not_confirmed", "timeout", "invalid_argument",
        "device_server", "internal"};

    static void everyErrorCodeHasItsException() {
        for (String code : CODES) {
            MobiumException e = MobiumException.from("x", "app_tap", Map.of("code", code));
            eq("code kept for " + code, code, e.code());
            yes(code + " has its own exception", e.getClass() != MobiumException.class);
        }
    }

    static void aToolFailureKeepsCodeRemedyAndDetails() {
        MobiumException e = MobiumException.from("no element matches text=Go", "app_tap",
                Map.of("code", "no_such_element", "remedy", "run app_map again",
                        "retryable", false, "details", Map.of("locator", "text=Go")));
        yes("no_such_element is NoSuchElementException", e instanceof NoSuchElementException);
        eq("message names the tool", "app_tap: no element matches text=Go", e.getMessage());
        eq("remedy kept", "run app_map again", e.remedy());
        eq("details kept", "text=Go", e.details().get("locator"));
        MobiumException t = MobiumException.from("timed out", "app_wait_for",
                Map.of("code", "timeout", "retryable", true));
        yes("timeout is TimedOutException and retryable", t instanceof TimedOutException && t.retryable());
    }

    static void anUnknownOrMissingCodeIsTheBaseException() {
        MobiumException u = MobiumException.from("new kind", "app_tap", Map.of("code", "something_new"));
        yes("an unknown code is the base class", u.getClass() == MobiumException.class);
        eq("an unknown code is kept", "something_new", u.code());
        MobiumException o = MobiumException.from("plain", "app_tap", null);
        eq("a daemon that sends no code gives error", "error", o.code());
    }

    // -- the smallest assertion library that will do -----------------------

    // -- hardening: the JSON reader ------------------------------------------

    static void jsonRefusesNestingThatWouldOverflowTheStack() {
        String deep = "[".repeat(200000) + "]".repeat(200000);
        boolean refused = false;
        try { Json.parse(deep); } catch (MobiumException e) { refused = true; }
        yes("200000 levels of nesting is a MobiumException, not a StackOverflowError", refused);
        String ok = "[".repeat(Json.MAX_DEPTH) + "]".repeat(Json.MAX_DEPTH);
        yes("nesting at the limit parses", Json.parse(ok) instanceof List);
    }

    static void jsonNumbersFollowTheGrammar() {
        for (String bad : new String[] { "+1", "01", "1.", ".5", "-", "1e", "1e+", "--1", "1-2", "0x10" }) {
            yes("number " + bad + " is refused as a MobiumException", refusedByJson(bad));
        }
        eq("zero", 0L, Json.parse("0"));
        eq("negative zero is a long", 0L, Json.parse("-0"));
        eq("exponent with a sign", -500d, Json.parse("-0.5e+3"));
        yes("too big for a long becomes a double", Json.parse("99999999999999999999") instanceof Double);
    }

    static void jsonEscapesAreExact() {
        eq("\\u with four digits", "A", Json.parse("\"\\u0041\""));
        for (String bad : new String[] { "\"\\u+041\"", "\"\\u 41a\"", "\"\\uzzzz\"", "\"\\u004\"",
                                         "\"\\u\uff11\uff11\uff11\uff11\"", "\"a\u0001b\"" }) {
            yes("string " + describe(bad) + " is refused as a MobiumException", refusedByJson(bad));
        }
        eq("surrogate pair", "\uD83D\uDC1B", Json.parse("\"\\ud83d\\udc1b\""));
    }

    static void jsonIntegerRefusesWhatDoesNotFit() {
        Map<String, Object> m = Json.asObject(Json.parse("{\"x\":2147483648,\"y\":2147483647}"));
        eq("Integer.MAX_VALUE fits", Integer.MAX_VALUE, Json.integer(m, "y"));
        boolean refused = false;
        try { Json.integer(m, "x"); } catch (MobiumException e) { refused = true; }
        yes("2^31 is refused rather than wrapped negative", refused);
    }

    static void jsonWritesNoNumberJsonCannotCarry() {
        for (double d : new double[] { Double.NaN, Double.POSITIVE_INFINITY }) {
            boolean refused = false;
            try { Json.write(Map.of("latitude", d)); } catch (InvalidArgumentException e) { refused = true; }
            yes(d + " is refused rather than written bare", refused);
        }
    }

    static boolean refusedByJson(String text) {
        try {
            Json.parse(text);
            return false;
        } catch (MobiumException e) {
            return true;
        } catch (RuntimeException e) {
            return false; // a NumberFormatException or the like: exactly what must not escape
        }
    }

    static void callTimeoutMustBePositive() {
        for (Duration bad : new Duration[] { Duration.ZERO, Duration.ofSeconds(-1), null }) {
            boolean refused = false;
            try { Mobium.builder().callTimeout(bad); } catch (IllegalArgumentException e) { refused = true; }
            yes("callTimeout(" + bad + ") is refused", refused);
        }
    }

    // -- hardening: the connection, against FakeMobium ------------------------

    static <T extends Throwable> T throwsA(Class<T> kind, Runnable r) {
        try {
            r.run();
        } catch (Throwable t) {
            if (kind.isInstance(t)) return kind.cast(t);
            throw new AssertionError("expected " + kind.getSimpleName() + ", got " + t, t);
        }
        return null;
    }

    static void itSkipsWhatIsNotTheAnswer() {
        try (Connection c = FakeProcess.connect("ok", null, null)) {
            Map<String, Object> r = Connection.dataOf(c.call("app_echo", Map.of("k", "v")));
            eq("the answer, past a notification, two unreadable lines and another id's reply",
                    "app_echo", Json.str(r, "tool"));
            eq("arguments arrive", "v", Json.str(Json.asObject(r.get("echo")), "k"));
        }
    }

    static void concurrentCallsAreSerialized() {
        // Measured before the lock: two requests arrived on one line.
        try (Connection c = FakeProcess.connect("ok", null, null)) {
            String[] answers = new String[8];
            List<Thread> threads = new ArrayList<>();
            for (int i = 0; i < answers.length; i++) {
                final int n = i;
                threads.add(new Thread(() -> {
                    try {
                        Map<String, Object> r = Connection.dataOf(c.call("slow", Map.of("n", n)));
                        answers[n] = Json.str(Json.asObject(r.get("echo")), "n");
                    } catch (RuntimeException e) {
                        answers[n] = e.getClass().getSimpleName();
                    }
                }));
            }
            long start = System.nanoTime();
            threads.forEach(Thread::start);
            for (Thread t : threads) {
                try { t.join(20000); } catch (InterruptedException e) { throw new AssertionError(e); }
            }
            long ms = (System.nanoTime() - start) / 1_000_000;
            boolean all = true;
            for (int i = 0; i < answers.length; i++) all &= String.valueOf(i).equals(answers[i]);
            yes("each of 8 threads got its own answer", all);
            yes("they ran one at a time (8 x 300ms)", ms >= 8 * 300 - 50);
        }
    }

    static void aNullArgumentIsRefusedBeforeItIsSent() {
        try (Mobium d = FakeProcess.mobium("ok")) {
            InvalidArgumentException e = throwsA(InvalidArgumentException.class, () -> d.tap((String) null));
            yes("a null target is InvalidArgumentException", e != null);
            yes("naming the argument", e != null && e.getMessage().contains("target"));
            yes("a null inside a varargs array is refused",
                    throwsA(InvalidArgumentException.class, () -> d.grant("com.example", "camera", null)) != null);
            yes("a malformed waypoint is refused",
                    throwsA(InvalidArgumentException.class, () -> d.followRoute(List.of(new double[] { 1, 2 }, new double[] { 1 }), 0)) != null);
            yes("an empty tool name is refused",
                    throwsA(InvalidArgumentException.class, () -> d.call(" ", null)) != null);
            yes("NaN is refused, not written as bare NaN",
                    throwsA(InvalidArgumentException.class, () -> d.setLocation(Double.NaN, 0)) != null);
            eq("and the connection is still fine", "app_current", Json.str(d.call("app_current", null), "tool"));
        }
    }

    static void aTimedOutCallEndsTheConnection() {
        try (Connection c = FakeProcess.connect("hang", Duration.ofMillis(500), null)) {
            long start = System.nanoTime();
            MobiumException first = throwsA(MobiumException.class, () -> c.call("app_map", null));
            long ms = (System.nanoTime() - start) / 1_000_000;
            yes("a call with no answer times out", first != null && ms < 5000);
            yes("saying why the connection is closed", first != null && first.getMessage().contains("callTimeout"));
            MobiumException second = throwsA(MobiumException.class, () -> c.call("app_map", null));
            yes("the next call is refused, not read out of step",
                    second != null && second.getMessage().contains("no longer usable"));
        }
    }

    static void anExitMidCallIsReportedWithItsStatus() {
        try (Connection c = FakeProcess.connect("exit", null, null)) {
            MobiumException e = throwsA(MobiumException.class, () -> c.call("app_map", null));
            yes("an exit mid-call names the status", e != null && e.getMessage().contains("status 3"));
            MobiumException again = throwsA(MobiumException.class, () -> c.call("app_map", null));
            yes("and the connection stays closed", again != null && again.getMessage().contains("no longer usable"));
        }
    }

    static void aFailedHandshakeLeavesNoProcess() {
        long start = System.nanoTime();
        MobiumException silent = throwsA(MobiumException.class,
                () -> FakeProcess.connect("mute", Duration.ofMillis(500), null).close());
        yes("a silent handshake fails within callTimeout",
                silent != null && (System.nanoTime() - start) / 1_000_000 < 5000);
        try {
            // Refused rather than silent: a timeout ends the process on its
            // own, so only a handshake that fails some other way shows whether
            // the constructor cleans up after itself. Measured before the fix:
            // it did not.
            Path pid = Files.createTempFile("mobium-fake", ".pid");
            MobiumException e = throwsA(MobiumException.class, () -> FakeProcess.connect("refuse", null, pid).close());
            yes("a refused handshake fails the connection", e != null);
            long p = Long.parseLong(Files.readString(pid).trim());
            boolean gone = ProcessHandle.of(p).map(h -> {
                try { return h.onExit().get(5, TimeUnit.SECONDS) != null; } catch (Exception x) { return false; }
            }).orElse(true);
            yes("and the process it started is not left running", gone);
            Files.deleteIfExists(pid);
        } catch (java.io.IOException e) {
            throw new AssertionError(e);
        }
    }

    static void closeIsIdempotentAndEndsAWaitingCall() {
        Connection c = FakeProcess.connect("hang", null, null);
        MobiumException[] seen = new MobiumException[1];
        Thread waiting = new Thread(() -> seen[0] = throwsA(MobiumException.class, () -> c.call("app_map", null)));
        waiting.start();
        try {
            Thread.sleep(300);
            c.close();
            waiting.join(15000);
        } catch (InterruptedException e) {
            throw new AssertionError(e);
        }
        yes("close from another thread ends a waiting call", !waiting.isAlive() && seen[0] != null);
        c.close();
        yes("a second close is harmless", true);
        MobiumException after = throwsA(MobiumException.class, () -> c.call("app_map", null));
        yes("a call after close says the connection was closed",
                after != null && after.getMessage().contains("closed"));
    }

    static void anAnswerWithNoIdFailsTheCallInFlight() {
        // mobium answers a request it cannot parse with an error that has no
        // id. Skipped as a notification would be, it left the call waiting
        // forever; the timeout is only there so a regression fails rather
        // than hangs.
        try (Connection c = FakeProcess.connect("noid", Duration.ofSeconds(5), null)) {
            InvalidArgumentException e = throwsA(InvalidArgumentException.class, () -> c.call("app_map", null));
            yes("an answer with no id fails the call as InvalidArgumentException", e != null);
            yes("saying the request was unreadable", e != null && e.getMessage().contains("could not read the request"));
            eq("and the connection is still in step", "app_current",
                    Json.str(Connection.dataOf(c.call("app_current", null)), "tool"));
        }
    }

    static void quitWarnsAboutWhatItDiscarded() {
        List<String> warned = new ArrayList<>();
        java.util.logging.Logger log = java.util.logging.Logger.getLogger("dev.mobium");
        java.util.logging.Handler handler = new java.util.logging.Handler() {
            @Override public void publish(java.util.logging.LogRecord r) { warned.add(r.getMessage()); }
            @Override public void flush() { }
            @Override public void close() { }
        };
        log.addHandler(handler);
        log.setUseParentHandlers(false);
        try {
            Mobium.builder().binary(FakeProcess.launcher("discards", null)).platform("android").start().quit();
            yes("quit warns about the recording",
                    warned.size() == 1 && warned.get(0).contains("the screen recording was discarded"));
            warned.clear();
            Mobium.builder().binary(FakeProcess.launcher("ok", null)).platform("android").start().quit();
            yes("quit warns about nothing when nothing was discarded", warned.isEmpty());
        } finally {
            log.removeHandler(handler);
            log.setUseParentHandlers(true);
        }
    }

    static void launchInstallAndNotificationsSendTheirOptions() {
        String fake = FakeProcess.launcher("ok", null);
        try (Mobium d = Mobium.builder().binary(fake).connect()) {
            Map<String, Object> opts = new java.util.LinkedHashMap<>();
            opts.put("activity", ".Cart");
            opts.put("timed", true);
            Map<String, Object> echo = Json.asObject(d.launchWith("com.example", opts).get("echo"));
            eq("launchWith sends the app", "com.example", Json.str(echo, "app"));
            eq("launchWith sends the activity", ".Cart", Json.str(echo, "activity"));
            eq("launchWith sends timed", Boolean.TRUE, echo.get("timed"));
            Map<String, Object> plain = Json.asObject(Json.parse(d.install(java.nio.file.Path.of("/tmp/a.apk"))));
            yes("install sends no grant unasked", !plain.containsKey("grant"));
            Map<String, Object> none = Json.asObject(Json.parse(d.installWithoutGrant(java.nio.file.Path.of("/tmp/a.apk"))));
            eq("installWithoutGrant sends grant false", Boolean.FALSE, none.get("grant"));
            Map<String, Object> all = Json.asObject(Json.parse(Json.str(d.notifications().get(0), "package")));
            yes("notifications sends no app unasked", !all.containsKey("app"));
            Map<String, Object> one = Json.asObject(Json.parse(Json.str(d.notificationsFrom("com.example").get(0), "package")));
            eq("notificationsFrom sends the app", "com.example", Json.str(one, "app"));
        }
    }

    static void startOpensTheSessionAndQuitEndsIt() {
        String fake = FakeProcess.launcher("ok", null);
        Mobium d = Mobium.builder().binary(fake).platform("ios").app("com.apple.Preferences").start();
        Session s = d.session();
        eq("start reports the device, platform, driver and app",
                new Session("fake-device", "ios", "wda", false, "com.apple.Preferences"), s);
        d.quit();
        yes("a second quit does nothing", throwsA(RuntimeException.class, d::quit) == null);
        yes("a call after quit fails", throwsA(MobiumException.class, d::current) != null);
        try (Mobium c = Mobium.builder().binary(fake).connect()) {
            yes("connect reports no session it did not start", c.session() == null);
        }
        Mobium[] kept = new Mobium[1];
        try (Mobium b = Mobium.builder().binary(fake).platform("android").start()) {
            kept[0] = b;
            eq("start in try-with-resources opens a session", "uiautomator2", b.session().driver());
        }
        yes("try-with-resources quits on the way out", throwsA(MobiumException.class, kept[0]::current) != null);
        try (Mobium b = Mobium.builder().binary(fake).platform("android").start()) {
            b.quit();
        }
        yes("closing after an explicit quit does nothing", true);

    }

    static void filesSendTheirArgumentsAndDecodeTheAnswer() {
        try (Mobium d = FakeProcess.mobium("ok")) {
            eq("upload sends the path alone", Map.of("path", "/tmp/a.pdf"),
                    d.upload("/tmp/a.pdf").get("echo"));
            eq("upload sends the name it is given", Map.of("path", "/tmp/a.pdf", "name", "b.pdf"),
                    d.upload("/tmp/a.pdf", "b.pdf").get("echo"));
            eq("upload with an app and no name leaves the name out", Map.of("path", "/tmp/a.pdf", "app", "com.example"),
                    d.upload("/tmp/a.pdf", null, "com.example").get("echo"));
            eq("upload with all three sends all three",
                    Map.of("path", "/tmp/a.pdf", "app", "com.example", "name", "b.pdf"),
                    d.upload("/tmp/a.pdf", "b.pdf", "com.example").get("echo"));
            yes("upload refuses a null path",
                    throwsA(InvalidArgumentException.class, () -> d.upload(null)) != null);

            eq("download to a path sends the name and path", Map.of("name", "a.pdf", "path", "/tmp/a.pdf"),
                    d.download("a.pdf", "/tmp/a.pdf").get("echo"));
            eq("download from an app sends it", Map.of("name", "a.pdf", "path", "/tmp/a.pdf", "app", "com.example"),
                    d.download("a.pdf", "/tmp/a.pdf", "com.example").get("echo"));
            eq("download with no path decodes the file", "file a.pdf",
                    new String(d.download("a.pdf"), java.nio.charset.StandardCharsets.UTF_8));
            eq("an empty file, which comes with no data, is zero bytes", 0, d.download("empty").length);
            yes("download refuses a null name",
                    throwsA(InvalidArgumentException.class, () -> d.download((String) null)) != null);

            List<Map<String, Object>> files = d.downloads();
            eq("downloads lists the folder", 1, files.size());
            eq("each file by name", "report.pdf", Json.str(files.get(0), "name"));
            eq("with its size", 5L, ((Number) files.get(0).get("bytes")).longValue());
            eq("downloads for an app reads the same answer", 1, d.downloads("com.example").size());

            eq("trace asks for the status with no arguments", Map.of(), d.trace().get("echo"));
            eq("traceStart sends the action alone", Map.of("action", "start"), d.traceStart().get("echo"));
            eq("traceStart sends the name", Map.of("action", "start", "name", "login"),
                    d.traceStart("login").get("echo"));
            eq("traceStart with a null name leaves it out", Map.of("action", "start"),
                    d.traceStart(null).get("echo"));
            eq("traceStart sends only what turns a default off",
                    Map.of("action", "start", "name", "login", "screenshots", false),
                    d.traceStart("login", false, true).get("echo"));
            eq("traceStart with no maps sends maps false", Map.of("action", "start", "maps", false),
                    d.traceStart(null, true, false).get("echo"));
            eq("traceStop sends the path", Map.of("action", "stop", "path", "/tmp/t.zip"),
                    d.traceStop("/tmp/t.zip").get("echo"));

            java.util.function.Function<byte[], String> shotSent = b -> new String(b, java.nio.charset.StandardCharsets.UTF_8);
            Path shot = Path.of(System.getProperty("java.io.tmpdir"), "mobium-shot-" + ProcessHandle.current().pid() + ".png");
            String quoted = Json.write(shot.toString());
            eq("screenshot() asks for the screen's pixels", "{\"size\":\"full\"}", shotSent.apply(d.screenshot()));
            eq("screenshot(\"half\") asks for half", "{\"size\":\"half\"}", shotSent.apply(d.screenshot("half")));
            eq("screenshot(path) saves the whole size", "{\"path\":" + quoted + ",\"size\":\"full\"}", shotSent.apply(d.screenshot(shot)));
            eq("screenshot(path, \"half\") saves half", "{\"path\":" + quoted + ",\"size\":\"half\"}", shotSent.apply(d.screenshot(shot, "half")));
            yes("traceStop refuses a null path",
                    throwsA(InvalidArgumentException.class, () -> d.traceStop(null)) != null);
        }
    }

    static void mapDiffSendsDiffAndReturnsTheDiff() {
        // The fake answers with a diff only when app_map is sent diff=true,
        // so a diff coming back at all is the argument arriving.
        try (Mobium d = FakeProcess.mobium("ok")) {
            eq("a plain map sends no diff", 0, d.map().size());

            Map<String, Object> first = d.mapDiff();
            eq("the first diff says so", true, first.get("first"));
            yes("and has no since", !first.containsKey("since"));
            eq("with nothing added", List.of(), first.get("added"));
            eq("nothing removed", List.of(), first.get("removed"));
            eq("and nothing changed", List.of(), first.get("changed"));

            Map<String, Object> next = d.mapDiff();
            yes("a later diff is not first", !next.containsKey("first"));
            eq("and says when the earlier map was taken", "2026-09-29T10:00:00Z", next.get("since"));
            List<Object> added = Json.asArray(next.get("added"));
            eq("one element was added", 1, added.size());
            eq("with the new map's ref", "@e3", Json.str(Json.asObject(added.get(0)), "ref"));
            List<Object> changed = Json.asArray(next.get("changed"));
            eq("one element changed", 1, changed.size());
            Map<String, Object> c = Json.asObject(changed.get(0));
            eq("its checked state, named", List.of("checked"), c.get("what"));
            eq("before carries the old ref", "@e1", Json.str(Json.asObject(c.get("before")), "ref"));
            eq("after carries the new map's ref", "@e2", Json.str(Json.asObject(c.get("after")), "ref"));
            eq("after carries the new state", true, Json.asObject(c.get("after")).get("checked"));
        }
    }

    private static void closeDetaches() throws java.io.IOException {
        // mobium ends the sessions a client started when the client goes
        // away, and a crash closes stdin just as close() does; without the
        // detach, close() would quit.
        java.nio.file.Path log = java.nio.file.Files.createTempFile("mobium-notify", ".log");
        java.nio.file.Files.delete(log);
        Mobium.builder().binary(FakeProcess.launcher("ok", null, log)).connect().close();
        String sent = java.nio.file.Files.exists(log) ? java.nio.file.Files.readString(log).trim().replace("\n", ",") : "";
        eq("close() sends the handshake's notification and then mobium/detach",
                "session=,notifications/initialized,mobium/detach", sent);

        // session() gives the connection a daemon of its own.
        java.nio.file.Path log2 = java.nio.file.Files.createTempFile("mobium-session", ".log");
        java.nio.file.Files.delete(log2);
        Mobium.builder().binary(FakeProcess.launcher("ok", null, log2)).session("run7").connect().close();
        String first = java.nio.file.Files.exists(log2) ? java.nio.file.Files.readAllLines(log2).get(0) : "";
        eq("session() reaches the pipe as MOBIUM_SESSION", "session=run7", first);
    }

    private static void eq(String what, Object want, Object got) {
        checks++;
        if (want == null ? got == null : want.equals(got)) return;
        failures++;
        System.out.printf("FAIL  %s%n        want %s%n        got  %s%n", what, want, got);
    }

    private static void yes(String what, boolean condition) {
        checks++;
        if (condition) return;
        failures++;
        System.out.printf("FAIL  %s%n", what);
    }

    private static String describe(String s) {
        return "\"" + s.replace("\n", "\\n").replace("\t", "\\t") + "\"";
    }
}
