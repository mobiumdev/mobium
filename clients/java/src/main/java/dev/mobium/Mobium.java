package dev.mobium;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.ArrayList;
import java.util.Base64;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.logging.Logger;

/**
 * Drives mobile apps on Android emulators, Android phones, iOS simulators
 * and iPhones.
 *
 * <p>Speaks to the same tool layer the CLI and the MCP server use, over
 * {@code mobium pipe}, so a Java program and a command cannot drift apart.
 * The {@code mobium} binary has to be on {@code PATH}, or named by
 * {@code MOBIUM_BIN_PATH}.
 *
 * <pre>{@code
 * try (Mobium device = Mobium.connect()) {
 *     device.launch("com.example.shop");
 *     Element signIn = device.waitFor("text=Sign in");
 *     device.tap(signIn.ref());
 * }
 * }</pre>
 *
 * <p>Refs like {@code @e1} are valid only for the screen they came from.
 * Every action re-resolves its target immediately before acting, retries
 * briefly while the screen settles, and scrolls to it if it is below the
 * fold — so a tap can follow another tap without a sleep in between.
 *
 * <p>Safe to share between threads, one call at a time: there is one pipe
 * underneath, and one device, so calls from two threads are serialized
 * rather than interleaved. {@link #close()} from another thread ends a call
 * that is waiting.
 */
public final class Mobium implements AutoCloseable {

    private static final Logger LOG = Logger.getLogger("dev.mobium");

    private final Connection conn;
    // What start() opened, so quit() ends that device's session even when
    // several are running. Null after connect().
    private Session session;
    private boolean quit;

    private Mobium(Connection conn) { this.conn = conn; }

    // -- connecting --------------------------------------------------------

    /**
     * Connects to mobium, for whichever device is running. It does not touch
     * the device: the session there opens on the first call that needs it, or
     * with {@link Builder#start()}.
     *
     * @return a connection; close it when done
     */
    public static Mobium connect() { return builder().connect(); }

    /**
     * Configures a connection or a session.
     *
     * @return a builder, which connects or starts when asked
     */
    public static Builder builder() { return new Builder(); }

    /** Options for {@link Mobium#connect()} and {@link Builder#start()}. */
    public static final class Builder {
        private Builder() { }

        private String binary = "";
        private String device = "";
        private String driver = "";
        private String platform = "";
        private String app = "";
        private Duration callTimeout;
        private String session;

        /**
         * The platform for {@link #start()}: {@code "android"}, {@code "ios"},
         * {@code "macos"} or {@code "windows"}. {@code "ios"} picks the wda
         * driver, and the last two their own, so none need be named.
         *
         * @param name {@code "android"}, {@code "ios"}, {@code "macos"} or {@code "windows"}
         * @return this builder
         */
        public Builder platform(String name) { this.platform = name; return this; }

        /**
         * An app for {@link #start()} to launch once the session is up.
         *
         * @param id a package name (Android) or bundle id (iOS)
         * @return this builder
         */
        public Builder app(String id) { this.app = id; return this; }

        /**
         * Pins the mobium executable, ahead of MOBIUM_BIN_PATH and PATH.
         *
         * @param path the mobium executable
         * @return this builder
         */
        public Builder binary(String path) { this.binary = path; return this; }

        /**
         * Targets one device by serial or UDID. Omit when only one is running.
         *
         * @param serial a serial (Android) or UDID (iOS)
         * @return this builder
         */
        public Builder device(String serial) { this.device = serial; return this; }

        /**
         * Chooses the driver: {@code uiautomator2} (default on Android),
         * {@code uiautomator} (installs nothing, slower, cannot type) or
         * {@code wda} (iOS simulators and iPhones).
         *
         * @param name {@code "uiautomator2"}, {@code "uiautomator"} or {@code "wda"}
         * @return this builder
         */
        public Builder driver(String name) { this.driver = name; return this; }

        /**
         * The longest any one call may take before the connection is given
         * up, the handshake included. Unlimited by default, because the first
         * session on an iPhone builds WebDriverAgent and that takes minutes.
         *
         * <p>A call that runs out <b>ends the connection</b>: there is one
         * pipe, replies are told apart only by id, and the late answer to an
         * abandoned call would be read as the answer to the next one. Every
         * call after throws, saying so; connect again. The device's session
         * lives in the daemon, so reconnecting is cheap. Set it well above the
         * longest {@link WaitFor#timeout} you use.
         *
         * @param timeout how long, positive
         * @return this builder
         */
        public Builder callTimeout(Duration timeout) {
            if (timeout == null || timeout.isZero() || timeout.isNegative()) {
                throw new IllegalArgumentException("a call timeout must be positive");
            }
            this.callTimeout = timeout;
            return this;
        }

        /**
         * A daemon of this connection's own, by name, as {@code MOBIUM_SESSION}
         * sets one. One daemon serves one call at a time across every device,
         * so parallel runs on different devices should each name one:
         * sharing, an emulator's calls waited behind a simulator's, 22.3s
         * against 0.3s. Keep it short; it is part of a socket path.
         *
         * @param name the daemon's name
         * @return this builder
         */
        public Builder session(String name) { this.session = name; return this; }

        /**
         * Connects and opens the session on the device: the device-side server is started now and, given an
         * {@link #app}, it is launched and in front when this returns.
         *
         * <p>Nothing requires it -- every call opens a session on first use --
         * but it puts the slow first start (installing UiAutomator2, building
         * WebDriverAgent on an iPhone) where it was asked for. End it with
         * {@link Mobium#quit()}, or in try-with-resources, which quits:
         *
         * <pre>{@code
         * try (Mobium device = Mobium.builder().platform("android").app("com.android.settings").start()) {
         *     device.map();
         * }
         * }</pre>
         *
         * @return a device with its session open
         */
        public Mobium start() {
            Mobium m = connect();
            Map<String, Object> args = new LinkedHashMap<>();
            args.put("action", "start");
            if (!platform.isBlank()) args.put("platform", platform);
            if (!app.isBlank()) args.put("app", app);
            try {
                m.session = Session.from(Connection.dataOf(m.conn.call("app_session", args)));
            } catch (RuntimeException e) {
                m.conn.close();
                throw e;
            }
            return m;
        }

        /**
         * Connects to mobium without touching the device.
         *
         * @return a connection; close it when done
         */
        public Mobium connect() {
            List<String> args = new ArrayList<>();
            if (!device.isBlank())  { args.add("--device");  args.add(device); }
            if (!driver.isBlank()) { args.add("--driver"); args.add(driver); }
            return new Mobium(new Connection(Connection.findBinary(binary), args, callTimeout, session));
        }
    }

    // -- reading -----------------------------------------------------------

    /**
     * Starts an Android emulator by its AVD's name, or an iOS simulator by its
     * name or UDID, and returns once it has booted, headless.
     *
     * @param name an AVD's name, or a simulator's name or UDID
     * @return device (its serial or UDID), name, platform, and already when it was running
     */
    public Map<String, Object> boot(String name) { return boot(name, false); }

    /**
     * Starts an emulator or a simulator, as {@link #boot(String)} does, with
     * the emulator's window shown when asked.
     *
     * @param name an AVD's name, or a simulator's name or UDID
     * @param window show the emulator's window
     * @return device (its serial or UDID), name, platform, and already when it was running
     */
    public Map<String, Object> boot(String name, boolean window) {
        return window ? data("app_boot", args("name", name, "window", true)) : data("app_boot", args("name", name));
    }

    /**
     * Shuts down an emulator or a simulator after ending the daemon's session
     * on it, and returns once it is gone. A real phone is refused.
     *
     * @param name a running emulator's serial or AVD name, or a booted simulator's UDID or name
     * @return device, and session_ended when this daemon had a session on it
     */
    public Map<String, Object> shutdown(String name) { return data("app_shutdown", args("name", name)); }

    /**
     * Every attached device and simulator.
     *
     * @return each attached device and simulator
     */
    public List<DeviceInfo> devices() {
        List<DeviceInfo> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_devices", null).get("devices"))) {
            out.add(DeviceInfo.from(Json.asObject(o)));
        }
        return out;
    }

    /**
     * The actionable elements on the current screen.
     *
     * <p>Refs are valid only for this screen. Call it again after anything
     * that changes the screen — or just act, since actions re-resolve their
     * target anyway.
     *
     * @return the elements, each with a ref
     */
    public List<Element> map() { return elements("app_map", null); }

    /**
     * Maps the screen and says how it differs from the last map of this
     * device: what appeared, what went away, and what changed its label, its
     * checked state or its place. Called after an action, it is what that
     * action just did.
     *
     * <p>{@code added} and {@code removed} are lists of elements;
     * {@code changed} holds {@code before}, {@code after} and {@code what},
     * which names each of {@code "label"}, {@code "checked"} and
     * {@code "moved"} that differs. {@code since} is when the earlier map was
     * taken. {@code first} is true when there was no earlier map to compare
     * with, and then the whole screen is in {@code added}. Refs in {@code added} and in each
     * {@code after} are the new map's, so they can be acted on at once; those
     * in {@code removed} and {@code before} belong to a screen that is gone.
     *
     * @return the diff, with {@code added}, {@code removed} and {@code changed},
     *         and {@code first} or {@code since}
     */
    public Map<String, Object> mapDiff() {
        return Json.asObject(data("app_map", args("diff", true)).get("diff"));
    }

    /**
     * The elements matching a locator, without acting on them.
     *
     * @param locator a locator, such as {@code "text=Sign in"} or {@code "testid=email"}
     * @return the matching elements, each with a ref
     */
    public List<Element> find(String locator) {
        return elements("app_find", args("locator", locator));
    }

    /**
     * The raw hierarchy — the page source — for when
     * {@link #map} leaves out the thing you need to see; map is what to act
     * on. {@code source} is the platform's XML, or in a WebView the page's
     * markup; {@code units} is "px" on Android and "pt" on iOS, where map, taps
     * and screenshots are in pixels, {@code scale} times as many.
     * {@code redacted} counts the password fields hidden.
     *
     * @return the hierarchy under {@code source}, with {@code units}, {@code scale} and {@code redacted}
     */
    public Map<String, Object> source() { return data("app_source", args()); }

    /**
     * Saves the raw hierarchy to a file, whatever its size: {@link #source()}
     * refuses one over 256KB.
     *
     * @param path where to save it
     * @return {@code path} and {@code bytes}, with {@code format}, {@code units}, {@code scale} and {@code redacted}
     */
    public Map<String, Object> source(Path path) { return data("app_source", args("path", path.toString())); }

    /**
     * Declares how to answer a dialog, so an action that meets it carries on:
     * when a dialog whose text contains {@code when} is in the way, press the
     * button captioned {@code press}. It names a button, not accept or
     * dismiss, because which button those press differs by platform and by
     * dialog. Captions match ignoring case.
     *
     * @param when text the dialog contains, ignoring case
     * @param press the caption of the button to press, ignoring case
     */
    public void addDialogRule(String when, String press) {
        act("app_dialogs", args("when", when, "press", press));
    }

    /**
     * The declared rules, each with how often it has answered.
     *
     * @return the rules, each with how often it has answered
     */
    public List<Map<String, Object>> dialogRules() {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_dialogs", args()).get("rules"))) out.add(Json.asObject(o));
        return out;
    }

    /** Removes every rule for this device. */
    public void clearDialogRules() { act("app_dialogs", args("clear", true)); }

    /**
     * Everything readable on screen.
     *
     * @return everything readable on screen
     */
    public String text() { return prose("app_text", args()); }

    /**
     * The text of one element, by ref or locator.
     *
     * @param target the element: a ref or a locator
     * @return the element's text
     */
    public String text(String target) { return prose("app_text", args("target", target)); }

    /**
     * The package name or bundle id of the foreground app.
     *
     * <p>Costs no extra device call: it reads the hierarchy a snapshot
     * fetches anyway. Use it to confirm a tap went where you expected.
     *
     * @return the foreground app's package name or bundle id
     */
    public String current() { return Json.str(data("app_current", null), "app"); }

    /**
     * Captures the screen as PNG.
     *
     * @return the PNG's bytes
     */
    public byte[] screenshot() { return screenshot("full"); }

    /**
     * Captures the screen as PNG at a size: {@code "full"}, or {@code "half"},
     * half the width and height, which a model reads as well for a quarter of
     * the image tokens. A point read off a half-size image is half the device
     * pixels {@link #tap(int, int)} takes.
     *
     * @param size {@code "full"} or {@code "half"}
     * @return the PNG's bytes
     */
    public byte[] screenshot(String size) {
        Map<String, Object> result = conn.call("app_screenshot", args("size", size));
        for (Object block : Json.asArray(result.get("content"))) {
            Map<String, Object> c = Json.asObject(block);
            if ("image".equals(Json.str(c, "type"))) {
                try {
                    return Base64.getDecoder().decode(Json.str(c, "data"));
                } catch (IllegalArgumentException e) {
                    throw new MobiumException("mobium returned an image that is not base64", e);
                }
            }
        }
        throw new MobiumException("mobium returned no image");
    }

    /**
     * Captures the screen as PNG and writes it to a file.
     *
     * @param path where to write the PNG
     * @return the PNG's bytes
     */
    public byte[] screenshot(Path path) { return screenshot(path, "full"); }

    /**
     * Captures the screen as PNG at a size and writes it to a file.
     *
     * @param path where to write the PNG
     * @param size {@code "full"} or {@code "half"}, as {@link #screenshot(String)}
     * @return the PNG's bytes
     */
    public byte[] screenshot(Path path, String size) {
        act("app_screenshot", args("path", path.toString(), "size", size));
        try {
            return Files.readAllBytes(path);
        } catch (IOException e) {
            throw new MobiumException("could not read back " + path, e);
        }
    }

    // -- waiting and scrolling ---------------------------------------------

    /**
     * Waits for an element to be on screen, for up to ten seconds.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @return the element, with a fresh ref, or null when the wait was for it to go away
     */
    public Element waitFor(String target) { return waitFor(target, WaitFor.visible()); }

    /**
     * Blocks until the screen agrees, instead of sleeping.
     *
     * <p>On success the screen is remapped, so the element returned already
     * has a ref that can be tapped without calling {@link #map()} first. Its
     * ref is empty when the map filters it out, as a plain text in a list.
     * Waiting for something to go away returns {@code null}: there is nothing
     * left to point at. If the condition never holds, the exception says what
     * was on screen instead, which is usually the answer.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param condition what to wait for, and how long
     * @return the element, with a fresh ref, or null when the wait was for it to go away
     */
    public Element waitFor(String target, WaitFor condition) {
        return element("app_wait_for", condition.args(target));
    }

    /**
     * Scrolls until an element is on screen and returns it with a ref.
     *
     * <p>{@link #map()} only sees what is currently visible. Tap, type and
     * long-press already scroll to a target that is not, so reach for this to
     * look without acting, or to scroll back up. This one scrolls down;
     * nothing in the hierarchy says which way a container scrolls, so for any
     * other way say so with {@link #scrollTo(String, String)}.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @return the element, with a fresh ref
     */
    public Element scrollTo(String target) { return scrollTo(target, "down"); }

    /**
     * Scrolls the given way until an element is on screen. Swiping the wrong
     * way is not a no-op, so if a swipe navigates instead of scrolling, it
     * stops after one.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param direction {@code "down"}, {@code "up"}, {@code "left"} or {@code "right"}
     * @return the element, with a fresh ref
     */
    public Element scrollTo(String target, String direction) {
        return element("app_scroll_to", args("target", target, "direction", direction));
    }

    // -- acting ------------------------------------------------------------

    /**
     * Taps a ref ({@code "@e5"}) or a locator ({@code "text=Sign In"}).
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void tap(String target) { act("app_tap", args("target", target)); }

    /**
     * Taps a point in device pixels.
     *
     * @param x the horizontal coordinate, in device pixels
     * @param y the vertical coordinate, in device pixels
     */
    public void tap(int x, int y) { act("app_tap", args("x", x, "y", y)); }

    /**
     * Taps twice, as one gesture rather than as two taps.
     *
     * <p>The same tool as {@link #tap(String)} with one argument set, so the
     * target is resolved the same way and refused the same way when the screen
     * has moved. The uiautomator dump driver refuses it: the window is
     * 40-300ms and nothing there controls the interval between two adb calls.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void doubleTap(String target) {
        act("app_tap", args("target", target, "double", true));
    }

    /**
     * Double-taps a point in device pixels.
     *
     * @param x the horizontal coordinate, in device pixels
     * @param y the vertical coordinate, in device pixels
     */
    public void doubleTap(int x, int y) {
        act("app_tap", args("x", x, "y", y, "double", true));
    }

    /**
     * Clicks a ref or a locator: {@link #tap(String)}, under a mouse's name for
     * it. Either works on either kind of device.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void click(String target) {
        tap(target);
    }

    /**
     * Clicks a point in device pixels.
     *
     * @param x the horizontal coordinate, in device pixels
     * @param y the vertical coordinate, in device pixels
     */
    public void click(int x, int y) {
        tap(x, y);
    }

    /**
     * Clicks twice, as one gesture: {@link #doubleTap(String)}, under a mouse's
     * name for it.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void doubleClick(String target) {
        doubleTap(target);
    }

    /**
     * Double-clicks a point in device pixels.
     *
     * @param x the horizontal coordinate, in device pixels
     * @param y the vertical coordinate, in device pixels
     */
    public void doubleClick(int x, int y) {
        doubleTap(x, y);
    }

    /**
     * Rests the pointer on an element without clicking, on a Mac. What the app
     * shows for it stays until the pointer moves, so call {@code map} next to
     * see it. A phone has no pointer, and throws.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void hover(String target) {
        act("app_hover", args("target", target));
    }

    /**
     * Rests the pointer on a point in device pixels, on a Mac.
     *
     * @param x the horizontal coordinate, in device pixels
     * @param y the vertical coordinate, in device pixels
     */
    public void hover(int x, int y) {
        act("app_hover", args("x", x, "y", y));
    }

    /**
     * Picks one element up, carries it onto another, and drops it.
     *
     * <p>Not a swipe with two targets: a swipe has no hold at either end, so
     * pointed at a reorderable row it scrolls the list instead of moving the
     * row. Both ends are resolved from one snapshot before anything is
     * touched.
     *
     * <p>Reports that the gesture was delivered. Whether the drop was accepted
     * is the app's own state, so call {@code map} again to see it.
     *
     * @param from what to pick up: a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param to where to drop it: a ref or a locator
     */
    public void drag(String from, String to) {
        act("app_drag", args("from", from, "to", to));
    }

    /**
     * Drags with the hold at each end spelled out, in milliseconds. Raise it
     * first when a drag picks nothing up: the default is 700, above Android's
     * 500ms long-press timeout, and some lists arm slower than that.
     *
     * @param from what to pick up: a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param to where to drop it: a ref or a locator
     * @param holdMillis how long to hold at each end, in milliseconds
     */
    public void drag(String from, String to, int holdMillis) {
        act("app_drag", args("from", from, "to", to, "hold_ms", holdMillis));
    }

    /**
     * Taps an element with several fingers at once, side by side — a
     * two-finger tap with 2, three with 3 (up to 5). On iOS three fingers can
     * reach the system instead of the app: three-finger gestures are undo,
     * redo, copy and paste there.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param fingers how many fingers, from 2 to 5
     */
    public void tapFingers(String target, int fingers) {
        act("app_tap", args("target", target, "fingers", fingers));
    }

    /**
     * Right-clicks an element, which opens a context menu on a Mac. A phone
     * throws; {@code longPress} opens a context menu there.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void rightClick(String target) {
        act("app_tap", args("target", target, "button", "right"));
    }

    /**
     * Holds one element with a finger while a second finger taps another; the
     * first lifts only after the second. Both are resolved before anything is
     * touched. Reports that the gesture was delivered; call {@code map} again
     * to see what it did. Android 15 and earlier only: on iOS XCTest adds a
     * zero-length touch at the second finger's target when the gesture starts,
     * and on Android 16 and later UiAutomator2's down times are rejected, so
     * both refuse with {@link UnsupportedException}.
     *
     * @param hold what the first finger holds: a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param tap what the second finger taps: a ref or a locator
     */
    public void pressTap(String hold, String tap) {
        act("app_press_tap", args("hold", hold, "tap", tap));
    }

    /**
     * Holds one element with a finger while a second finger drags from one
     * element to another. Not {@link #drag(String, String)}, which is one
     * finger carrying something: here one finger anchors and the other moves.
     * Android 15 and earlier only, for {@link #pressTap}'s reasons.
     *
     * @param hold what the first finger holds: a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param from where the second finger starts: a ref or a locator
     * @param to where the second finger ends: a ref or a locator
     */
    public void pressDrag(String hold, String from, String to) {
        act("app_press_drag", args("hold", hold, "from", from, "to", to));
    }

    /**
     * Types into an element, after what it holds. Pass {@code ""} to clear it.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param text the text to type; {@code ""} clears the field
     */
    public void type(String target, String text) {
        act("app_type", args("target", target, "text", text));
    }

    /**
     * Clears an element and types into it, replacing what it held.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param text the text the field should hold
     */
    public void fill(String target, String text) {
        act("app_fill", args("target", target, "text", text));
    }

    /**
     * Drags across the middle of the screen: {@code "up"}, {@code "down"},
     * {@code "left"} or {@code "right"}. The finger moves that way, so
     * {@code "up"} scrolls a page down.
     *
     * @param direction {@code "up"}, {@code "down"}, {@code "left"} or {@code "right"}: the way the finger moves
     */
    public void swipe(String direction) { act("app_swipe", args("direction", direction)); }

    /**
     * Swipes across an element, after the checks a tap makes — part of the
     * way, which reveals a list row's swipe actions without performing the
     * first. Map again and tap the action you mean.
     *
     * @param target a ref from map() or a locator
     * @param direction {@code "up"}, {@code "down"}, {@code "left"} or {@code "right"}: the way the finger moves
     */
    public void swipe(String target, String direction) {
        act("app_swipe", args("target", target, "direction", direction));
    }

    /**
     * Drags between two points in device pixels.
     *
     * @param x1 where the finger lands, horizontally, in device pixels
     * @param y1 where the finger lands, vertically, in device pixels
     * @param x2 where the finger lifts, horizontally, in device pixels
     * @param y2 where the finger lifts, vertically, in device pixels
     */
    public void swipe(int x1, int y1, int x2, int y2) {
        act("app_swipe", args("x1", x1, "y1", y1, "x2", x2, "y2", y2));
    }

    /**
     * Presses and holds an element.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void longPress(String target) { act("app_long_press", args("target", target)); }

    /**
     * Presses and holds an element for a given time.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param duration how long to hold
     */
    public void longPress(String target, Duration duration) {
        act("app_long_press", args("target", target, "duration_ms", duration.toMillis()));
    }

    // -- app lifecycle -----------------------------------------------------

    /**
     * Brings an app to the foreground by package name or bundle id, and waits
     * for it to actually be in front. Discards every ref from the previous
     * screen.
     *
     * @param app the package name (Android) or bundle id (iOS)
     */
    public void launch(String app) { act("app_launch", args("app", app)); }

    /**
     * Launches an app on an iOS simulator with the hit probe loaded in it:
     * every action on an element in it then asks UIKit where the touch goes
     * first, and is refused when it would land elsewhere — an overlay hidden
     * from accessibility included. A real iPhone and Android refuse.
     *
     * @param app the bundle id
     */
    public void launchWithHitTest(String app) { act("app_launch", args("app", app, "hit_test", true)); }

    /**
     * Launches an app with Mobium's gray-box library turned on: the app
     * says when it is busy, and every action waits for it to be idle before
     * finding its target. It needs an app built with the library.
     *
     * @param app the bundle id
     */
    public void launchWithGrayBox(String app) { act("app_launch", args("app", app, "gray_box", true)); }

    /**
     * Launches an app with options, which start it afresh: {@code arguments}
     * (a list) and {@code environment} (a map) on iOS; {@code activity},
     * {@code action}, {@code data} and {@code extras} (a map) on Android,
     * where {@code timed} reports how long the activity took to draw.
     * {@code fresh} stops the app first. A platform's options are refused on
     * the other.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @param options the options, keyed as app_launch names them
     * @return the answer, with launch_state and launch_ms for a timed launch
     */
    public Map<String, Object> launchWith(String app, Map<String, Object> options) {
        Map<String, Object> a = new LinkedHashMap<>(options);
        a.put("app", app);
        return data("app_launch", a);
    }

    /**
     * Stops a running app.
     *
     * @param app the package name (Android) or bundle id (iOS)
     */
    public void terminate(String app) { act("app_terminate", args("app", app)); }

    /**
     * Installs a local .apk or .app, returning the absolute path installed.
     *
     * @param path the .apk or .app to install
     * @return the absolute path installed
     */
    public String install(Path path) {
        return Json.str(data("app_install", args("path", path.toString())), "path");
    }

    /**
     * Installs as {@link #install(Path)} does, but on Android grants no
     * runtime permission, so the app's prompts can be tested. That one grants
     * every permission there; iOS grants none either way.
     *
     * @param path the .apk or .app to install
     * @return the absolute path installed
     */
    public String installWithoutGrant(Path path) {
        return Json.str(data("app_install", args("path", path.toString(), "grant", false)), "path");
    }

    /**
     * Removes an app, verified by listing afterwards — {@code adb uninstall}
     * reports success when it has only removed the updates to a system app.
     *
     * @param app the package name (Android) or bundle id (iOS)
     */
    public void uninstall(String app) { act("app_uninstall", args("app", app)); }

    /**
     * Deletes an app's data and leaves it installed — a fresh install's state,
     * without reinstalling. The answer holds {@code emptied}, {@code kept} and,
     * on Android, {@code still_granted}: {@code pm clear} revokes the runtime
     * permissions the user granted. An iOS simulator keeps its privacy grants
     * and keychain; a real iPhone refuses.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @return what was emptied and kept, and on Android what is still granted
     */
    public Map<String, Object> clearData(String app) {
        return data("app_clear_data", args("app", app));
    }

    /**
     * Resets an app on a real iPhone, which cannot clear one in place: it is
     * uninstalled and installed again from its own bundle. Its data container
     * is read back empty, and its privacy permissions, which nothing outside
     * the app can read, are listed under {@code not_read_back}. Any other
     * device refuses a bundle, since it clears in place.
     *
     * @param app the app's bundle id
     * @param bundle the app's own .app or .ipa
     * @return what was emptied, and what was reset and not read back
     */
    public Map<String, Object> clearData(String app, Path bundle) {
        return data("app_clear_data", args("app", app, "path", bundle.toString()));
    }

    // -- files -------------------------------------------------------------

    /**
     * Puts a local file where the device keeps downloads, under its own name,
     * so an app's file picker finds it: Android's shared Download folder, or
     * on iOS the Documents folder of the app in front, which the Files app
     * shows under On My iPhone. Android's picker reads MediaStore rather than
     * the folder, so the file is indexed and read back there; {@code checked}
     * says how it was confirmed. On a real iPhone it is the same folder,
     * and the upload is confirmed by reading its bytes back. A relative
     * path is this process's.
     *
     * @param path the file on this machine to upload
     * @return the {@code name} it was given, {@code where} it went, its {@code bytes}, and how it was {@code checked}
     */
    public Map<String, Object> upload(String path) {
        return data("app_upload", args("path", path));
    }

    /**
     * Puts a local file where the device keeps downloads, under the name
     * given. See {@link #upload(String)}.
     *
     * @param path the file on this machine to upload
     * @param name the name to give it on the device — a name, not a path
     * @return the {@code name} it was given, {@code where} it went, its {@code bytes}, and how it was {@code checked}
     */
    public Map<String, Object> upload(String path, String name) {
        return data("app_upload", args("path", path, "name", name));
    }

    /**
     * Puts a local file into a named app's Documents on iOS. Android has one
     * Download folder for every app and ignores the app, so a test written
     * for both platforms can name it on both. Pass null for the file's own
     * name. See {@link #upload(String)}.
     *
     * @param path the file on this machine to upload
     * @param name the name to give it on the device, or null for the file's own
     * @param app  the bundle id whose Documents it goes to (iOS)
     * @return the {@code app}, the {@code name} it was given, {@code where} it went, its {@code bytes}, and how it was {@code checked}
     */
    public Map<String, Object> upload(String path, String name, String app) {
        Map<String, Object> args = args("path", path, "app", app);
        if (name != null && !name.isBlank()) args.put("name", name);
        return data("app_upload", args);
    }

    /**
     * Brings a file back from where the device keeps downloads — Android's
     * shared Download folder, or on iOS the Documents of the app in front —
     * and saves it on this machine. The copy's size is read back against the
     * device's, a real iPhone's included. A relative path is this
     * process's.
     *
     * @param name the file's name in the folder, as {@link #downloads()} lists it
     * @param path where to save it on this machine
     * @return the absolute {@code path} it was saved to, {@code where} it came from, its {@code bytes}, and how it was {@code checked}
     */
    public Map<String, Object> download(String name, String path) {
        return data("app_download", args("name", name, "path", path));
    }

    /**
     * Brings a file back from a named app's Documents on iOS and saves it on
     * this machine. Android ignores the app. See {@link #download(String, String)}.
     *
     * @param name the file's name in the folder
     * @param path where to save it on this machine
     * @param app  the bundle id whose Documents to read (iOS)
     * @return the absolute {@code path} it was saved to, {@code where} it came from, its {@code bytes}, and how it was {@code checked}
     */
    public Map<String, Object> download(String name, String path, String app) {
        return data("app_download", args("name", name, "path", path, "app", app));
    }

    /**
     * Sends a local file or folder to a path on the device and reads every
     * file's size back there. On Android the path is absolute
     * ({@code /sdcard/...}, {@code /data/local/tmp/...}); on iOS it is a path in
     * the data container of the app in front.
     *
     * @param local      the file or folder on this machine
     * @param devicePath where it goes on the device
     * @return the transfer, with {@code files} and {@code folder}
     */
    public Map<String, Object> pushPath(String local, String devicePath) {
        return data("app_upload", args("path", local, "device_path", devicePath));
    }

    /**
     * As {@link #pushPath(String, String)}, into an app: on Android a path in
     * its private data, which needs a debuggable build; on iOS a path in its
     * data container.
     *
     * @param local      the file or folder on this machine
     * @param devicePath where it goes, inside the app
     * @param app        the package or bundle id
     * @return the transfer, with {@code files} and {@code folder}
     */
    public Map<String, Object> pushPath(String local, String devicePath, String app) {
        return data("app_upload", args("path", local, "device_path", devicePath, "app", app));
    }

    /**
     * Brings back the file or folder at a path on the device — the paths
     * {@link #pushPath(String, String)} takes — and checks every file's size.
     *
     * @param devicePath the file or folder on the device
     * @param path       where to save it; a folder needs one that does not exist yet
     * @return the transfer, with {@code files} and {@code folder}
     */
    public Map<String, Object> pullPath(String devicePath, String path) {
        return data("app_download", args("device_path", devicePath, "path", path));
    }

    /**
     * As {@link #pullPath(String, String)}, from inside an app.
     *
     * @param devicePath the file or folder, inside the app
     * @param path       where to save it on this machine
     * @param app        the package or bundle id
     * @return the transfer, with {@code files} and {@code folder}
     */
    public Map<String, Object> pullPath(String devicePath, String path, String app) {
        return data("app_download", args("device_path", devicePath, "path", path, "app", app));
    }

    /**
     * Brings a file back from where the device keeps downloads and returns
     * its contents, which arrive in the answer as base64. See
     * {@link #download(String, String)}.
     *
     * @param name the file's name in the folder
     * @return the file's bytes
     */
    public byte[] download(String name) {
        return decoded(data("app_download", args("name", name)));
    }

    /**
     * What the device's download folder holds: Android's shared Download
     * folder, or on iOS the Documents of the app in front. Each map has
     * {@code name}, {@code bytes} and {@code modified}. A real iPhone
     * answers the same.
     *
     * @return each file in the folder
     */
    public List<Map<String, Object>> downloads() { return files(args()); }

    /**
     * What a named app's Documents hold on iOS. Android has one Download
     * folder for every app and ignores the app. See {@link #downloads()}.
     *
     * @param app the bundle id whose Documents to list (iOS)
     * @return each file in the folder
     */
    public List<Map<String, Object>> downloads(String app) { return files(args("app", app)); }

    private List<Map<String, Object>> files(Map<String, Object> args) {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_download", args).get("files"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    private static byte[] decoded(Map<String, Object> transfer) {
        if (!transfer.containsKey("data")) {
            // The daemon omits an empty field, so an empty file has no data.
            Object bytes = transfer.get("bytes");
            if (bytes instanceof Number && ((Number) bytes).longValue() == 0) return new byte[0];
            throw new MobiumException("mobium returned no file");
        }
        try {
            return Base64.getDecoder().decode(Json.str(transfer, "data"));
        } catch (IllegalArgumentException e) {
            throw new MobiumException("mobium returned a file that is not base64", e);
        }
    }

    /**
     * One step for {@link #batch(List)}: a tool and the arguments it takes on
     * its own.
     *
     * @param tool      the tool, e.g. {@code "app_tap"}
     * @param arguments its arguments, or null for none
     * @return the step
     */
    public static Map<String, Object> step(String tool, Map<String, Object> arguments) {
        if (tool == null || tool.isBlank()) throw invalid("a step needs a tool name");
        Map<String, Object> s = new LinkedHashMap<>();
        s.put("name", tool);
        s.put("arguments", arguments == null ? new LinkedHashMap<String, Object>() : arguments);
        return s;
    }

    /**
     * Runs several tools in order, on this device, in one call:
     *
     * <pre>{@code
     * device.batch(List.of(
     *     Mobium.step("app_tap", Map.of("target", "text=Sign in")),
     *     Mobium.step("app_wait_for", Map.of("target", "text=Welcome"))));
     * }</pre>
     *
     * Every step is checked before the first runs, and the batch stops at the
     * first failure, throwing that step's own exception; its {@code details()}
     * hold {@code step} and what {@code completed} before it.
     *
     * @param steps the steps, each from {@link #step(String, Map)}
     * @return each step's {@code name}, {@code text} and {@code data}, in order
     */
    public List<Map<String, Object>> batch(List<Map<String, Object>> steps) {
        if (steps == null || steps.isEmpty()) throw invalid("a batch needs at least one step");
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_batch", args("steps", new ArrayList<Object>(steps))).get("steps"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * The network: {@code airplane}, {@code online}, and the shaping —
     * {@code latency_ms}, {@code download_kbps}, {@code upload_kbps}, zero for
     * none. Android only.
     *
     * @return the network, read from the device
     */
    public Map<String, Object> network() {
        return data("app_network", null);
    }

    /**
     * Turns airplane mode on or off and waits for the network to follow — on
     * an emulator or a real Android phone.
     *
     * @param offline true for airplane mode
     * @return the network, read back
     */
    public Map<String, Object> setOffline(boolean offline) {
        return data("app_network", args("offline", offline));
    }

    /**
     * Adds latency to each round trip and limits download and upload, in
     * kbit/s, replacing any shaping set before; zero is none. Needs root, so
     * an emulator.
     *
     * @param latencyMs milliseconds added to each round trip
     * @param downloadKbps the download limit
     * @param uploadKbps the upload limit
     * @return the network, read back
     */
    public Map<String, Object> shapeNetwork(int latencyMs, int downloadKbps, int uploadKbps) {
        return data("app_network", args("latency_ms", latencyMs, "download_kbps", downloadKbps,
                "upload_kbps", uploadKbps));
    }

    /**
     * Points the device's HTTP proxy at {@code host:port} — {@code 127.0.0.1}
     * is this machine's, through adb reverse — or takes it off with an empty
     * string. Any Android device.
     *
     * @param hostport the proxy, or empty for none
     * @return the network, read back
     */
    public Map<String, Object> setProxy(String hostport) {
        return data("app_network", args("proxy", hostport));
    }

    /**
     * Removes the shaping and the proxy and turns airplane mode off.
     *
     * @return the network, read back
     */
    public Map<String, Object> resetNetwork() {
        return data("app_network", args("reset", true));
    }

    /**
     * The battery: {@code level} in percent, {@code state} (charging,
     * discharging, not_charging, full or unknown) and on Android
     * {@code plugged}. An iOS simulator has none: {@code present} is false.
     *
     * @return the battery
     */
    public Map<String, Object> battery() {
        return data("app_battery", null);
    }

    /**
     * What time the device thinks it is: {@code time} (RFC 3339, in its own
     * offset), {@code zone}, and {@code clock} — "device", or "mac" on an iOS
     * simulator, which has no clock of its own.
     *
     * @return the device's clock
     */
    public Map<String, Object> deviceTime() {
        return data("app_time", null);
    }

    /**
     * Shakes an emulator or simulator — what shake-to-undo and shake-to-report
     * listen for. Whether the app reacts is up to its own detector, so check
     * the screen after. A real phone refuses.
     */
    public void shake() {
        act("app_shake", args());
    }

    /**
     * Biometrics on an emulator or simulator: {@code status}, {@code enroll}
     * or {@code unenroll}, {@code reset} to give an emulator's sensor a fresh
     * count of failed touches, or {@code match} / {@code nomatch} to present a
     * matching or a stranger's face or finger to the prompt that is up. The
     * answer has {@code kind} (face or fingerprint), {@code enrolled}, and
     * for a match or non-match the {@code outcome} read back: accepted, not
     * recognized, failed (the prompt gave up) or locked out. With no prompt
     * up it throws rather than sending to nothing. A real phone refuses,
     * except to an app's gray box: in a gray-box launch of a build made with
     * {@code MOBIUM_GRAYBOX_BIOMETRICS=1}, {@code match}, {@code nomatch} and
     * {@code cancel} answer the app's {@code GrayBox.authenticate}, and
     * {@code through} is {@code gray box}.
     *
     * @param action status, enroll, unenroll, reset, match, nomatch or cancel
     * @return what was found or done
     */
    public Map<String, Object> biometric(String action) {
        return data("app_biometric", args("action", action));
    }

    /**
     * Asks UIKit's own hit test, below accessibility, whether a tap on the
     * target would reach it. Throws when the touch would go elsewhere,
     * naming what would take it and whether accessibility can see it. iOS
     * only, and opt-in: it attaches lldb to the app, about two seconds on a
     * simulator and nine on an iPhone, where the app must be a development
     * build.
     *
     * @param target a ref from map, or a locator
     * @return the point a tap would use, and that it reaches the target
     */
    public Map<String, Object> hitTest(String target) {
        return data("app_hit_test", args("target", target));
    }

    /**
     * Calls a hook the app registered with Mobium's gray-box library, by
     * name, and returns what it answered — sign in, seed data, raise a toast,
     * without walking the UI. The app must have been launched with
     * {@link #launchWithGrayBox}. A name the app never registered is an
     * InvalidArgumentException naming the ones it did.
     *
     * @param name the hook's name, as the app registered it
     * @param args the hook's arguments, in order
     * @return what the hook returned, decoded from JSON
     */
    public Object hook(String name, String... args) {
        Map<String, Object> d = data("app_hook", args("hook", name, "args", java.util.Arrays.asList(args)));
        return d == null ? null : d.get("result");
    }

    /**
     * Runs the platform's own accessibility audit on the screen in front: on
     * iOS, Apple's, on a simulator or an iPhone (iOS 17 and later); on
     * Android, Mobium's checks on the hierarchy, contrast not among them.
     *
     * @return {@code findings}, each with its type, summary, detail, element,
     *     a locator when it has one, and bounds in device pixels when the
     *     audit names an element
     */
    public Map<String, Object> audit() {
        return data("app_audit", args());
    }

    /**
     * Asks the platform's assistant in typed text: Gemini or Google Assistant
     * on Android, Siri on a real iPhone. The answer holds the
     * {@code assistant}, the {@code answer} text it showed (empty when it
     * showed none a screen read can see), the app in {@code front}
     * afterward, {@code typed} (always true) and {@code closed}.
     *
     * @param request what to ask, as a person would type it
     * @param app the app expected to come forward, or null; {@code reached}
     *     says whether the assistant handed the request to it. Required for a
     *     request that acts for the owner — a call, a message, a purchase
     * @param timeoutSeconds how long to wait for an app or an answer; 0 is 15
     * @return the assistant, its answer, the app in front, and with an app
     *     named, whether it was reached
     */
    public Map<String, Object> assistant(String request, String app, double timeoutSeconds) {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("request", request);
        if (app != null && !app.isBlank()) args.put("app", app);
        if (timeoutSeconds > 0) args.put("timeout", timeoutSeconds);
        return data("app_assistant", args);
    }

    /**
     * What the screen reader says: VoiceOver on a real iPhone, TalkBack on
     * Android. The screen reader must be on. The answer holds the
     * {@code screen_reader} and its {@code steps}, each the sentence
     * {@code said} and the {@code element} it was said about when that can
     * be told; a walk also says why it {@code ended}.
     *
     * @param target an element to put the cursor on first, or null for
     *     wherever it is
     * @param walk whether to move forward through the screen, reporting each
     *     sentence
     * @param limit the most moves a walk makes; 0 is 40
     * @return the screen reader, and what it said about what
     */
    public Map<String, Object> speech(String target, boolean walk, int limit) {
        Map<String, Object> args = new LinkedHashMap<>();
        if (target != null && !target.isBlank()) args.put("target", target);
        if (walk) args.put("walk", true);
        if (limit > 0) args.put("limit", limit);
        return data("app_speech", args);
    }

    /**
     * Starts listening to what the screen reader says, before an action.
     *
     * @return that it is listening
     */
    public Map<String, Object> listenStart() {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("listen", "start");
        return data("app_speech", args);
    }

    /**
     * Stops listening, after an action: waits for the screen reader to go quiet and
     * answers with every sentence it said since {@link #listenStart()}, each
     * step with its {@code cause} on Android — {@code focus}, {@code announcement} or
     * {@code change}.
     *
     * @return what TalkBack said while listening
     */
    public Map<String, Object> listenStop() {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("listen", "stop");
        return data("app_speech", args);
    }

    /**
     * One app's state, for any app: {@code state} is not_installed,
     * not_running, background or foreground. An app under its own permission
     * prompt is still in front, and {@code covered_by} names the prompt's
     * process. On iOS a background app also has {@code suspended}.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @return its state
     */
    public Map<String, Object> appState(String app) {
        return data("app_state", args("app", app));
    }

    /**
     * Sends the app in front away and brings it back, resumed rather than
     * relaunched, confirmed in front again — how a resume path is tested.
     *
     * @param seconds how long it stays away, more than 0 and at most 180
     */
    public void background(double seconds) {
        act("app_background", args("seconds", seconds));
    }

    /**
     * Sends a named app, which must be in front, away and brings it back.
     *
     * @param seconds how long it stays away, more than 0 and at most 180
     * @param app     the package name (Android) or bundle id (iOS)
     */
    public void background(double seconds, String app) {
        act("app_background", args("seconds", seconds, "app", app));
    }

    /**
     * Opens a URL or deep link — the quickest way to a specific screen — and
     * returns the app that ended up in the foreground.
     *
     * @param url the URL or deep link
     * @return the app that ended up in the foreground
     */
    public String openUrl(String url) {
        return Json.str(data("app_open_url", args("url", url)), "app");
    }

    /**
     * Gives a URL or deep link to one app, so no other app can take it. On
     * iOS a web link arrives as a URL, not as a universal link.
     *
     * @param url the URL or deep link
     * @param app the package or bundle id to give it to
     * @return the app that ended up in the foreground
     */
    public String openUrl(String url, String app) {
        return Json.str(data("app_open_url", args("url", url, "app", app)), "app");
    }

    /**
     * Apps someone installed. A stock emulator ships about 240 system ones.
     *
     * @return the installed apps
     */
    public List<App> apps() { return apps(false); }

    /**
     * Installed apps, optionally including the platform's own.
     *
     * @param includeSystem whether to list the apps the platform ships with too
     * @return the installed apps
     */
    public List<App> apps(boolean includeSystem) {
        List<App> out = new ArrayList<>();
        Map<String, Object> d = data("app_list_apps", args("system", includeSystem));
        for (Object o : Json.asArray(d.get("apps"))) out.add(App.from(Json.asObject(o)));
        return out;
    }

    // -- device state ------------------------------------------------------

    /**
     * Grants permissions up front, so no dialog blocks the flow.
     *
     * <p>Names are cross-platform ({@code "camera"}, {@code "location"},
     * {@code "contacts"}, …); {@code "all"} grants everything the app
     * declares, and a platform name such as {@code "android.permission.NFC"}
     * also works. On Android the result is verified by reading the state
     * back, because {@code pm grant} reports success for permissions the app
     * never declared.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @param permissions cross-platform names such as {@code "camera"}, {@code "all"}, or platform names
     */
    public void grant(String app, String... permissions) {
        act("app_grant", args("app", app, "permissions", permissions));
    }

    /**
     * Denies permissions, to test how the app behaves without them.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @param permissions cross-platform names such as {@code "camera"}, {@code "all"}, or platform names
     */
    public void revoke(String app, String... permissions) {
        act("app_revoke", args("app", app, "permissions", permissions));
    }

    /**
     * Puts permissions back to asking. Naming an app resets only that app's,
     * on both platforms; on Android that stops the app if it had a permission
     * granted.
     *
     * @param app the package name or bundle id; null to reset every app on the device
     */
    public void resetPermissions(String app) {
        act("app_reset_permissions", app == null ? args() : args("app", app));
    }

    /**
     * The device's light/dark setting.
     *
     * @return {@code "light"} or {@code "dark"}
     */
    public String appearance() { return Json.str(data("app_appearance", null), "appearance"); }

    /**
     * Changes the light/dark setting and returns the new one. {@code "light"},
     * {@code "dark"}, or {@code "auto"} on Android only. Discards the refs
     * from the last map.
     *
     * @param mode {@code "light"}, {@code "dark"}, or {@code "auto"} on Android
     * @return the setting now in force
     */
    public String appearance(String mode) {
        return Json.str(data("app_appearance", args("appearance", mode)), "appearance");
    }

    /**
     * Every accessibility setting the device has, by name — reduce_motion,
     * bold_text, increase_contrast and the rest. A setting the platform lacks
     * is absent.
     *
     * @return each setting's value, by name
     */
    public Map<String, String> accessibility() {
        Map<String, Object> settings = Json.asObject(data("app_accessibility", null).get("settings"));
        Map<String, String> out = new java.util.LinkedHashMap<>();
        if (settings != null) {
            for (Map.Entry<String, Object> e : settings.entrySet()) {
                out.put(e.getKey(), String.valueOf(e.getValue()));
            }
        }
        return out;
    }

    /**
     * One accessibility setting.
     *
     * @param setting the setting, such as {@code "reduce_motion"}
     * @return the setting's value
     */
    public String accessibility(String setting) {
        return Json.str(data("app_accessibility", args("setting", setting)), "value");
    }

    /**
     * Changes one accessibility setting for the rest of the session and
     * returns its new value, confirmed by reading it back; the device is put
     * back as it was when the session ends. A switch takes {@code "on"} or
     * {@code "off"}; text_size a category (iOS); text_scale a number such as
     * {@code "1.3"} (Android). A real iPhone refuses. Discards the refs from
     * the last map.
     *
     * @param setting the setting, such as {@code "reduce_motion"}
     * @param value {@code "on"} or {@code "off"} for a switch, a category for text_size, a number for text_scale
     * @return the new value, as read back
     */
    public String setAccessibility(String setting, String value) {
        return Json.str(data("app_accessibility", args("setting", setting, "value", value)), "value");
    }

    /**
     * Which way the screen is turned. A screen that merely happens to be
     * portrait can rotate under you, so {@link #orientationLocked()} is a
     * separate question.
     *
     * @return {@code "portrait"}, {@code "landscape"}, {@code "portrait-reverse"} or {@code "landscape-reverse"}
     */
    public String orientation() { return Json.str(data("app_orientation", null), "orientation"); }

    /**
     * Whether the orientation is pinned rather than following the sensor.
     *
     * @return true when the orientation is pinned
     */
    public boolean orientationLocked() {
        return Json.bool(data("app_orientation", null), "locked");
    }

    /**
     * Turns the screen and pins it there; {@code "auto"} hands it back to the
     * sensor. {@code "portrait"}, {@code "landscape"},
     * {@code "portrait-reverse"} or {@code "landscape-reverse"} — not
     * left/right, which the two platforms name differently. Discards the refs
     * from the last map, since bounds do not survive a rotation.
     *
     * @param mode {@code "portrait"}, {@code "landscape"}, {@code "portrait-reverse"}, {@code "landscape-reverse"} or {@code "auto"}
     * @return the orientation now in force
     */
    public String orientation(String mode) {
        return Json.str(data("app_orientation", args("orientation", mode)), "orientation");
    }

    /**
     * Reads the screen, or makes an Android device pretend to be another.
     *
     * <p>A flow that works on the screen you happen to have is a flow tested
     * once. Pass a profile name to apply it, or {@code "reset"} to put the
     * device back — an override outlives this session. Applying one discards
     * the refs from the last map, because nothing is where it was.
     *
     * <p>On iOS the screen is fixed when the simulator is created, so this
     * reads only and names the simulator to boot instead.
     *
     * @return the screen's size, density and profile, and with {@code inspect} its findings
     */
    public Map<String, Object> screen() { return screen("", false); }

    /**
     * Reads or applies a screen profile, optionally reporting layout findings.
     *
     * <p>With {@code inspect}, the answer carries {@code findings}: elements
     * past the edge, touch targets below the platform minimum, text the
     * platform truncated, and tappable elements with nothing to announce.
     * Treat a touch-target finding as worth a look rather than a defect —
     * Android can enlarge a tap area without changing an element's bounds.
     *
     * @param profile a screen profile's name, {@code "reset"}, or empty to only read
     * @param inspect whether to report layout findings
     * @return the screen's size, density and profile, and with {@code inspect} its findings
     */
    public Map<String, Object> screen(String profile, boolean inspect) {
        Map<String, Object> args = new LinkedHashMap<>();
        if (profile != null && !profile.isBlank()) args.put("profile", profile);
        if (inspect) args.put("inspect", true);
        return data("app_screen", args);
    }

    /**
     * Turns two fingers about an element or the screen, positive clockwise.
     * Pass an empty target for the middle of the screen.
     *
     * <p>Reports that the gesture was delivered and nothing more, and this one
     * is harder still to confirm than a zoom: nothing in either hierarchy
     * reports a rotation, and there is no WebView property to ask either.
     *
     * @param degrees how far to turn, in degrees, positive clockwise
     * @param target what to turn about: a ref or a locator, or empty for the middle of the screen
     */
    public void rotate(double degrees, String target) {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("degrees", degrees);
        if (target != null && !target.isEmpty()) { args.put("target", target); }
        data("app_rotate", args);
    }

    /**
     * Pinches apart or together, about an element or the screen. Pass an
     * empty target for the middle of the screen.
     *
     * <p>Reports that the gesture was delivered and nothing more: neither
     * platform exposes a zoom level in the accessibility hierarchy, so
     * confirming a zoom means asking whatever was zoomed — a WebView can
     * answer with {@code visualViewport.scale} through {@link #eval}.
     *
     * @param direction {@code "in"} to pinch apart, {@code "out"} to pinch together
     * @param target what to pinch about: a ref or a locator, or empty for the middle of the screen
     */
    public void zoom(String direction, String target) {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("direction", direction);
        if (target != null && !target.isEmpty()) { args.put("target", target); }
        data("app_zoom", args);
    }

    /**
     * Puts a checkbox or switch into a state, rather than toggling it.
     *
     * <p>Idempotent: asking for a state it is already in does nothing, which
     * is what makes it safe to call without reading first. Anything with no
     * checked state is refused rather than tapped, and a radio cannot be
     * unchecked — a group is cleared by choosing a different member.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     * @param value true to check it or turn it on, false to clear it or turn it off
     */
    public void set(String target, boolean value) {
        data("app_set", args("target", target, "value", value));
    }

    /**
     * {@code set(target, false)}: a checkbox cleared, a switch turned off.
     *
     * @param target a ref from {@link #map()} such as {@code "@e5"}, or a locator such as {@code "text=Sign in"}
     */
    public void unset(String target) {
        set(target, false);
    }

    /**
     * What a system dialog says, or an empty string when none is up.
     *
     * <p>A permission prompt is another process's window, not the app's, and
     * reading it needs no knowledge of what the buttons say.
     *
     * @return the dialog's text, or an empty string when none is up
     */
    public String alert() {
        return Json.str(data("app_alert", null), "text");
    }

    /**
     * Accepts or dismisses a dialog of one or two buttons.
     *
     * <p>accept is yes and dismiss is no, so a two-button permission prompt is
     * granted by accept and denied by dismiss, in any language. A dialog of
     * three or more is refused, naming its buttons — more than one may mean
     * yes, as on iOS's location prompt — so press one with
     * {@link #pressAlertButton(String)}.
     *
     * @param accept true to accept, false to dismiss
     */
    public void answerAlert(boolean accept) {
        data("app_alert", args("action", accept ? "accept" : "dismiss"));
    }

    /**
     * Types into a dialog's field, then accepts or dismisses it, in one call.
     * A plain alert has no field, and the platform refuses the text. What
     * accept and dismiss press is as for {@link #answerAlert(boolean)}.
     *
     * @param accept true to accept, false to dismiss
     * @param text what to type into the prompt's field first
     */
    public void answerAlert(boolean accept, String text) {
        data("app_alert", args("action", accept ? "accept" : "dismiss", "text", text));
    }

    /**
     * Presses a dialog's button by its caption, on any dialog — one of three
     * buttons or an app's own included. A caption matches in any case and
     * with straight or curly quotes.
     *
     * @param button the caption, as a read of the dialog lists it
     * @return the caption pressed
     */
    public String pressAlertButton(String button) {
        return Json.str(data("app_alert", args("button", button)), "pressed");
    }

    /**
     * Presses a dialog's button by its position from 1, in the order the
     * dialog shows them, which does not depend on the device's language.
     *
     * @param position the button's position, from 1
     * @return the caption pressed
     */
    public String pressAlertButton(int position) {
        return pressAlertButton(String.valueOf(position));
    }

    /**
     * What the device clipboard holds.
     *
     * <p>iOS only. On Android 10 and later only an app with focus may read the
     * clipboard and the UiAutomator2 server has no activity, so it would
     * answer "empty" for a clipboard that is full — this throws there instead.
     *
     * @return the clipboard's text
     */
    public String clipboard() {
        return Json.str(data("app_clipboard", null), "text");
    }

    /**
     * Writes the device clipboard. On iOS the write is confirmed by reading it
     * back; on Android it is reported as sent, nothing there being able to
     * read it.
     *
     * @param text what to put on the clipboard
     */
    public void setClipboard(String text) {
        data("app_clipboard", args("text", text));
    }

    /**
     * Where the device believes it is.
     *
     * <p>{@code mock} says this fix was injected; {@code mocking} says a test
     * provider is installed now. They differ after {@link #clearLocation()},
     * because Android keeps the last known position after the provider that
     * supplied it is gone.
     *
     * <p>Android only. {@code simctl location} has no {@code get}, so on iOS
     * this throws rather than returning a position it never read.
     *
     * @return the position, and whether it was injected
     */
    public Location location() {
        Map<String, Object> d = data("app_location", null);
        return new Location(Json.dbl(d, "latitude"), Json.dbl(d, "longitude"),
                Json.bool(d, "mock"), Json.bool(d, "mocking"), Json.bool(d, "known"));
    }

    /**
     * Places the device at a coordinate.
     *
     * <p>On Android this goes through a test provider, is read back, and works
     * on real hardware. On iOS it goes through simctl and cannot be confirmed:
     * returning means the request was accepted, not that an app will read it.
     *
     * @param latitude in degrees, north positive
     * @param longitude in degrees, east positive
     */
    public void setLocation(double latitude, double longitude) {
        data("app_location", args("latitude", latitude, "longitude", longitude));
    }

    /**
     * Removes the injected position. Does not clear the device's last known
     * location, which Android caches.
     */
    public void clearLocation() {
        data("app_location", args("clear", true));
    }

    /**
     * Moves along two or more waypoints over time, each a
     * {@code {latitude, longitude}} pair, at {@code speedMPS} meters per
     * second — pass 0 for the default.
     *
     * <p>On iOS the simulator interpolates the route itself; on Android the
     * daemon steps a test provider once a second, the platform having no
     * route command. Either way this returns as the route starts.
     *
     * @param waypoints two or more {@code {latitude, longitude}} pairs, in degrees
     * @param speedMPS meters per second, or 0 for the default
     */
    public void followRoute(List<double[]> waypoints, double speedMPS) {
        if (waypoints == null) throw invalid("waypoints must not be null");
        List<Object> wp = new ArrayList<>();
        for (double[] p : waypoints) {
            if (p == null || p.length != 2) throw invalid("each waypoint is {latitude, longitude}");
            wp.add(List.of(p[0], p[1]));
        }
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("waypoints", wp);
        if (speedMPS > 0) { args.put("speed", speedMPS); }
        data("app_location", args);
    }

    /**
     * Follows a GPX file, read on the machine running the daemon.
     *
     * @param path the GPX file, on the machine running the daemon
     * @param speedMPS meters per second, or 0 for the default
     */
    public void followGpx(String path, double speedMPS) {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("gpx", path);
        if (speedMPS > 0) { args.put("speed", speedMPS); }
        data("app_location", args);
    }

    /**
     * Language tags pinned for an app; empty means it follows the device.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @return the tags now pinned; empty when the app follows the device
     */
    public List<String> appLocale(String app) {
        List<String> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_locale", args("app", app)).get("locales"))) {
            out.add(String.valueOf(o));
        }
        return out;
    }

    /**
     * Runs one app in a chosen language; an empty tag follows the device
     * again. Android 13 and later.
     *
     * <p>What this confirms is that the device stored the tag, not that the
     * app has a translation for it — Android reports no difference — so check
     * the screen. Relaunch the app for it to re-render.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @param tags language tags such as {@code "ja-JP"}, or empty to follow the device
     * @return the tags now pinned; empty when the app follows the device
     */
    public List<String> appLocale(String app, String tags) {
        List<String> out = new ArrayList<>();
        Object raw = data("app_locale", args("app", app, "locale", tags)).get("locales");
        for (Object o : Json.asArray(raw)) {
            out.add(String.valueOf(o));
        }
        return out;
    }

    /**
     * Presses a hardware button: {@code "back"}, {@code "home"},
     * {@code "recents"}, {@code "volume-up"} or {@code "volume-down"}; a
     * remote's D-pad, {@code "dpad-up"}, {@code "dpad-down"},
     * {@code "dpad-left"}, {@code "dpad-right"} and {@code "select"}; or a
     * media key, {@code "play-pause"}, {@code "stop"}, {@code "next"},
     * {@code "previous"}, {@code "rewind"} or {@code "fast-forward"}. A D-pad
     * press reports where focus went.
     *
     * <p>On Android back is primary navigation. iOS has no back button by
     * design and throws with what to do instead, rather than sending an edge
     * swipe — a different event an app can tell apart. Any press can move the
     * screen, so the refs from the last map are discarded.
     *
     * @param button a button name, as listed above
     */
    public void press(String button) { data("app_press", args("button", button)); }

    /**
     * Presses a key or a shortcut on a Mac: {@code "escape"},
     * {@code "cmd+shift+r"}. A named key or one character, after modifiers
     * joined by + (cmd, shift, option, ctrl). Sent, not confirmed. A phone
     * throws; type text with {@code type} or {@code fill}.
     *
     * @param keys the key, with its modifiers
     */
    public void pressKeys(String keys) { data("app_press", args("keys", keys)); }

    /**
     * Goes back with the key and says where it went.
     *
     * @return {@code foreground}, the app in front afterwards; {@code left}, the app back closed,
     *     absent when it stayed in front; {@code title}, an iOS navigation bar's; and {@code confirmed}
     */
    public Map<String, Object> back() { return back(false); }

    /**
     * Goes back and says where it went. With {@code gesture} it is a swipe in from the left edge
     * rather than the key: the only back iOS has, and refused on an Android device that navigates
     * with buttons.
     *
     * @param gesture a swipe in from the left edge rather than the key
     * @return {@code foreground}, the app in front afterwards; {@code left}, the app back closed,
     *     absent when it stayed in front; {@code title}, an iOS navigation bar's; and {@code confirmed}
     */
    public Map<String, Object> back(boolean gesture) {
        return gesture ? data("app_press", args("button", "back", "gesture", true))
                       : data("app_press", args("button", "back"));
    }

    /**
     * Whether the screen is locked.
     *
     * @return true when the screen is locked
     */
    public boolean screenLocked() { return Json.bool(data("app_lock", null), "locked"); }

    /**
     * Locks or unlocks the screen, confirmed against the device. A state
     * rather than a power-button press: power is a toggle, so asking twice
     * leaves the device where it started. A device with a PIN, pattern or
     * password cannot be unlocked from outside and throws, except an
     * emulator with mobium's PIN, which mobium types.
     *
     * @param locked true to lock, false to unlock
     * @return whether the screen is locked now, as read back
     */
    public boolean screenLocked(boolean locked) {
        return Json.bool(data("app_lock", args("state", locked ? "lock" : "unlock")), "locked");
    }

    /**
     * Simulates an incoming call: {@code "ring"}, {@code "accept"} or
     * {@code "hang"}. Emulator only — a real phone cannot be made to ring
     * from outside.
     *
     * <p>Not named {@code call}: that is the raw tool-call escape hatch.
     *
     * @param action {@code "ring"}, {@code "accept"} or {@code "hang"}
     */
    public void incomingCall(String action) { data("app_call", args("action", action)); }

    /**
     * Simulates an incoming call from a given number. Emulator only.
     *
     * @param action {@code "ring"}, {@code "accept"} or {@code "hang"}
     * @param number the caller's number
     */
    public void incomingCall(String action, String number) {
        data("app_call", args("action", action, "number", number));
    }

    /**
     * Delivers a simulated text message. Emulator only.
     *
     * @param text the message body
     */
    public void sms(String text) { data("app_sms", args("text", text)); }

    /**
     * Delivers a simulated text message from a given number. Emulator only.
     *
     * @param text the message body
     * @param from the sender's number
     */
    public void sms(String text, String from) { data("app_sms", args("text", text, "from", from)); }

    /**
     * Console output from the current WebView since the last call, including
     * uncaught errors and unhandled promise rejections. Each read drains what
     * it returns, so it reports what happened since the last call. Capture
     * starts when the context is entered, so a page's initial load is already
     * over by then.
     *
     * @return each console entry since the last call
     */
    public List<Map<String, Object>> logs() {
        List<Map<String, Object>> out = new ArrayList<>();
        // Named, because with no source the tool follows the context and
        // would read the device log on the native shell.
        for (Object o : Json.asArray(data("app_logs", args("source", "webview")).get("entries"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * The device's own log since the last read: logcat on Android, the
     * unified log on an iOS simulator, what a real iPhone's session has captured. The map has {@code entries} — each with
     * time, level, tag, pid and message — and {@code skipped}, lines newer than
     * the last read that the limit dropped, which will not come back. The
     * first read returns the most recent lines. Pass null or zero to leave a
     * filter unset.
     *
     * @param app only this app's lines, or null for every app
     * @param level the lowest level to include, or null for every level
     * @param lines the most lines to return, or 0 for the default
     * @return the lines under {@code entries}, and how many were {@code skipped}
     */
    public Map<String, Object> deviceLogs(String app, String level, int lines) {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("source", "device");
        if (app != null && !app.isBlank()) args.put("app", app);
        if (level != null && !level.isBlank()) args.put("level", level);
        if (lines > 0) args.put("lines", lines);
        return data("app_logs", args);
    }

    /**
     * Records the screen: action "start", or "stop" with a path to save the
     * video; null asks whether one is running. Stop returns the file's frames
     * and duration, read from its own header; a still screen is one frame on
     * Android, which is not a failure. A relative path is this process's.
     *
     * @param action {@code "start"}, {@code "stop"}, or null to ask whether one is running
     * @param path where to save the video on stop, or null
     * @return whether a recording is running, or on stop its frames and duration
     */
    public Map<String, Object> record(String action, String path) {
        Map<String, Object> args = new LinkedHashMap<>();
        if (action != null && !action.isBlank()) args.put("action", action);
        if (path != null && !path.isBlank()) args.put("path", path);
        return data("app_record", args);
    }

    /**
     * Captures what the device plays: action "start", or "stop" with a path
     * to save a WAV; null asks whether a capture is running. Stop returns a
     * {@code timeline} of segments — {@code from} and {@code to} in
     * nanoseconds, {@code sound}, and for a sound its {@code hz} (0 with no
     * one pitch) and {@code level} in dBFS, and the {@code volumes} it was
     * taken at. Assert on sound, silence and pitch; the level follows the
     * device's volume, and at its lowest a playing app is silence. An
     * Android emulator only.
     * A relative path is this process's.
     *
     * @param action {@code "start"}, {@code "stop"}, or null to ask whether one is running
     * @param path where to save the WAV on stop, or null
     * @return whether a capture is running, or on stop its timeline
     */
    public Map<String, Object> audio(String action, String path) {
        Map<String, Object> args = new LinkedHashMap<>();
        if (action != null && !action.isBlank()) args.put("action", action);
        if (path != null && !path.isBlank()) args.put("path", path);
        return data("app_audio", args);
    }

    /**
     * Starts a capture for an app: stop then reports what interrupted it — a
     * call muting it, a ringtone, alarm or notification over it — in
     * {@code interruptions}. {@link #audio(String, String)} with "start" uses
     * the app in front. On an Android phone only the interruptions are
     * recorded: nothing outside it hears the sound.
     *
     * @param app the app's package
     * @return that a capture is running
     */
    public Map<String, Object> audioStart(String app) {
        return data("app_audio", args("action", "start", "app", app));
    }

    /**
     * Stops a capture as an assertion: saves the WAV at path and checks the
     * sounds it held, in order — each a map with {@code hz}, and optional
     * {@code min_ms} and {@code max_ms}; an empty list is silence. A sound of
     * ignoreMs or less on its own does not count, but short ones that run on
     * into each other do; null keeps the default of 200. Anything
     * else throws NotConfirmedException saying what was heard, and the
     * capture is still saved.
     *
     * @param path where to save the WAV
     * @param expect the sounds to hear, in order
     * @param ignoreMs how short a sound may be and not count, or null
     * @return the capture's timeline and volumes
     */
    public Map<String, Object> audioExpect(String path, List<Map<String, Object>> expect, Integer ignoreMs) {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("action", "stop");
        args.put("path", path);
        args.put("expect", expect);
        if (ignoreMs != null) args.put("ignore_ms", ignoreMs);
        return data("app_audio", args);
    }

    /**
     * Starts recording this session as a trace: from now on every call on the
     * device is a step, with the screen after it and the map's elements drawn
     * over it, until {@link #traceStop(String)} saves it. A password is not
     * recorded, only its length; other typed text is, in the call's result
     * and the screen after it. On a real phone the screenshots are its
     * owner's screen; see {@link #traceStart(String, boolean, boolean)}
     * to keep none. One trace per device, and ending the session discards it.
     *
     * @return the {@code device} and whether it is {@code tracing}
     */
    public Map<String, Object> traceStart() {
        return data("app_trace", args("action", "start"));
    }

    /**
     * Starts a trace with a title. See {@link #traceStart()}.
     *
     * @param name the trace's title, as the viewers show it, or null for none
     * @return the {@code device} and whether it is {@code tracing}
     */
    public Map<String, Object> traceStart(String name) {
        return traceStart(name, true, true);
    }

    /**
     * Starts a trace, choosing what is kept after each call. See
     * {@link #traceStart()}. With screenshots false no screen is kept, which
     * is the choice for somebody else's phone.
     *
     * @param name the trace's title, as the viewers show it, or null for none
     * @param screenshots whether to keep the screen after each call
     * @param maps whether to draw the map's elements over each screenshot
     * @return the {@code device} and whether it is {@code tracing}
     */
    public Map<String, Object> traceStart(String name, boolean screenshots, boolean maps) {
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("action", "start");
        if (name != null && !name.isBlank()) args.put("name", name);
        if (!screenshots) args.put("screenshots", false);
        if (!maps) args.put("maps", false);
        return data("app_trace", args);
    }

    /**
     * Stops the trace and saves it as a zip in Vibium's record format,
     * which player.vibium.dev opens. A relative path
     * is this process's.
     *
     * @param path where to save the trace on this machine, a {@code .zip}
     * @return the {@code calls} it recorded, the absolute {@code path} and its {@code bytes}
     */
    public Map<String, Object> traceStop(String path) {
        return data("app_trace", args("action", "stop", "path", path));
    }

    /**
     * Whether a trace is running on the device, and if so for how long and
     * over how many calls.
     *
     * @return whether it is {@code tracing}, its {@code calls} so far, and the time {@code elapsed}
     */
    public Map<String, Object> trace() {
        return data("app_trace", new LinkedHashMap<>());
    }

    /**
     * The soft keyboard: read it, type at the focused field, press a key, or
     * hide it. With nulls and false, returns {@code shown} and the
     * {@code focused} field — a password's value is never shown. Text is added
     * to the end of the focused field and confirmed; key is "enter", "delete"
     * or "space", after any text; hide hides the keyboard, confirmed, alone.
     * Throws {@link NoSuchElementException} when nothing has focus.
     *
     * @param text text to add at the end of the focused field, or null
     * @param key {@code "enter"}, {@code "delete"} or {@code "space"}, or null
     * @param hide whether to hide the keyboard
     * @return whether the keyboard is {@code shown}, and the {@code focused} field
     */
    public Map<String, Object> keyboard(String text, String key, boolean hide) {
        Map<String, Object> args = new LinkedHashMap<>();
        if (text != null) args.put("text", text);
        if (key != null && !key.isBlank()) args.put("key", key);
        if (hide) args.put("hide", true);
        return data("app_keyboard", args);
    }

    /**
     * The crashes the device recorded, newest first: each map has id, time,
     * kind (crash, native_crash or anr), app and summary. Not drained — asking
     * twice shows a crash twice. Pass null for every app and zero for the
     * default limit.
     *
     * @param app only this app's crashes, or null for every app
     * @param limit the most to return, or 0 for the default
     * @return the crashes, newest first
     */
    public List<Map<String, Object>> crashes(String app, int limit) {
        Map<String, Object> args = new LinkedHashMap<>();
        if (app != null && !app.isBlank()) args.put("app", app);
        if (limit > 0) args.put("limit", limit);
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_crashes", args).get("crashes"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * One crash report in full, by an id from {@link #crashes}; the text is under {@code text}.
     *
     * @param id an id from {@link #crashes}
     * @return the report, or an empty map when there is no such crash
     */
    public Map<String, Object> crash(String id) {
        List<Object> found = Json.asArray(data("app_crashes", args("id", id)).get("crashes"));
        return found.isEmpty() ? Map.of() : Json.asObject(found.get(0));
    }

    /**
     * Runs a JavaScript expression in the current WebView; objects come back as JSON.
     *
     * @param expression a JavaScript expression
     * @return the expression's value; an object comes back as JSON
     */
    public String eval(String expression) {
        return Json.str(data("app_eval", args("expression", expression)), "value");
    }

    /**
     * The current WebView's cookies: the ones its page's URL is sent, HttpOnly
     * ones included. Needs a web context -- {@link #context(String)} first.
     * Each map has Vibium's keys: name, value, domain, path,
     * expires (seconds since the epoch, absent for a session cookie),
     * httpOnly, secure and sameSite.
     *
     * @return the page's cookies
     */
    public List<Map<String, Object>> cookies() {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_cookies", args("action", "get")).get("cookies"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * Sets each cookie on the current page and reads the store back, so one
     * the browser accepted and stored expired throws
     * {@link NotConfirmedException}. Each needs name and value; the rest
     * default to the page's host, "/" and a session cookie.
     *
     * @param cookies the cookies, as maps with the keys {@link #cookies()} answers
     */
    public void setCookies(List<Map<String, Object>> cookies) {
        data("app_cookies", args("action", "set", "cookies", new ArrayList<Object>(cookies)));
    }

    /**
     * Deletes the current page's cookies, or with a name only those called
     * that.
     *
     * @param name the cookie to delete; none deletes them all
     */
    public void clearCookies(String... name) {
        if (name.length > 0 && name[0] != null && !name[0].isEmpty()) {
            data("app_cookies", args("action", "clear", "name", name[0]));
        } else {
            data("app_cookies", args("action", "clear"));
        }
    }

    /**
     * The current page's storage state, in the shape Vibium saves: cookies, and origins, each with origin, localStorage and
     * sessionStorage.
     *
     * @return the storage state
     */
    public Map<String, Object> storage() {
        return Json.asObject(data("app_storage", args("action", "get")).get("state"));
    }

    /**
     * Restores a saved state: its cookies, and each origin's storage into the
     * page only if the page is on that origin.
     *
     * @param state a storage state, as {@link #storage()} answers it
     */
    public void setStorage(Map<String, Object> state) {
        data("app_storage", args("action", "restore", "state", state));
    }

    /** Empties the current page's cookies, localStorage and sessionStorage. */
    public void clearStorage() {
        data("app_storage", args("action", "clear"));
    }

    /**
     * What is in the notification shade — how a test asserts an app posted
     * what it should. Each map has package, title and text.
     *
     * @return each notification, with its package, title and text
     */
    public List<Map<String, Object>> notifications() {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_notifications", null).get("notifications"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * Only one app's notifications. A real Android phone's shade is its
     * owner's, so there {@link #notifications()} is refused and this is the
     * way to read it.
     *
     * @param app the package name (Android) or bundle id (iOS)
     * @return each of its notifications, with package, title and text
     */
    public List<Map<String, Object>> notificationsFrom(String app) {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_notifications", args("app", app)).get("notifications"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * The device's clock, in milliseconds since the epoch, to pass as
     * {@code sinceMs} to {@link #waitForNotification} after the action that
     * posts one (Android).
     *
     * @param app the package whose notifications to read, or null; required
     *     on a real Android phone
     * @return the device's clock, or 0 where the platform does not give one
     */
    public long notificationsNow(String app) {
        Object now = data("app_notifications", app != null ? args("app", app) : null).get("now_ms");
        return now instanceof Number ? ((Number) now).longValue() : 0;
    }

    /**
     * Waits for a notification whose title or text contains {@code text}. On
     * Android a banner is not in the screen's tree, so this is how to wait for
     * one.
     *
     * @param text what the notification's title or text must contain
     * @param app the package whose notifications to watch, or null; required
     *     on a real Android phone
     * @param sinceMs from {@link #notificationsNow} before the action, so an
     *     older notification with the same text does not count; 0 for none
     * @param timeout how long to wait before failing
     * @return the notification, with its package, title, text and posted_ms
     */
    public Map<String, Object> waitForNotification(String text, String app, long sinceMs, Duration timeout) {
        Map<String, Object> a = args("wait_for", text, "timeout_ms", timeout.toMillis());
        if (app != null) a.put("app", app);
        if (sinceMs != 0) a.put("since_ms", sinceMs);
        List<Object> found = Json.asArray(data("app_notifications", a).get("notifications"));
        return found.isEmpty() ? new LinkedHashMap<>() : Json.asObject(found.get(0));
    }

    /**
     * Android's system toasts up now, the one on screen first. A system toast
     * is not in the screen's tree, so {@code text} and {@code waitFor} cannot
     * see it.
     *
     * @return each toast, with its package and text
     */
    public List<Map<String, Object>> toasts() {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_toasts", null).get("toasts"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * Only one app's toasts. A real Android phone's toasts are its owner's,
     * so there {@link #toasts()} is refused and this is the way to read them.
     *
     * @param app the package name
     * @return each of its toasts, with package and text
     */
    public List<Map<String, Object>> toastsFrom(String app) {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_toasts", args("app", app)).get("toasts"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * Waits for a system toast whose text contains {@code text}. A toast is
     * gone in 2 to 3.5 seconds: call this straight after the action that
     * raises one.
     *
     * @param text what the toast's text must contain
     * @param app the package whose toasts to watch, or null for every app's
     * @param timeout how long to wait before failing
     * @return the toast, with its package and text
     */
    public Map<String, Object> waitForToast(String text, String app, Duration timeout) {
        Map<String, Object> a = args("text", text, "timeout_ms", timeout.toMillis());
        if (app != null) a.put("app", app);
        List<Object> found = Json.asArray(data("app_toasts", a).get("toasts"));
        return found.isEmpty() ? new LinkedHashMap<>() : Json.asObject(found.get(0));
    }

    /**
     * Puts a notification in the shade as an interruption, confirmed by
     * reading the shade back.
     *
     * @param title the notification's title
     * @param text the notification's body
     */
    public void postNotification(String title, String text) {
        data("app_notifications", args("title", title, "text", text));
    }

    /**
     * Puts a notification in the shade under the default title, "Mobium".
     *
     * @param text the notification's body
     */
    public void postNotification(String text) {
        data("app_notifications", args("text", text));
    }

    /**
     * Opens or closes the notification panel. A notification cannot be tapped
     * until the shade is open: until then it is not on screen and
     * {@link #map()} cannot see it. Discards the refs from the last map.
     *
     * @param open true to open the shade, false to close it
     */
    public void shade(boolean open) {
        data("app_notifications", args("shade", open ? "open" : "close"));
    }

    /**
     * The device timezone.
     *
     * @return the zone, as an IANA name
     */
    public String timezone() { return Json.str(data("app_timezone", null), "timezone"); }

    /**
     * Changes the device timezone and returns the new one. Takes an IANA name
     * such as {@code "Asia/Tokyo"}; confirmed by reading it back, since an
     * unknown zone is accepted by the device and ignored. Works on real
     * hardware, unlike {@link #incomingCall} and {@link #sms}.
     *
     * @param tz an IANA zone name, such as {@code "Asia/Tokyo"}
     * @return the zone now in force, as read back
     */
    public String timezone(String tz) {
        return Json.str(data("app_timezone", args("timezone", tz)), "timezone");
    }

    // -- contexts ----------------------------------------------------------

    /**
     * The automatable contexts: the native shell plus any WebViews.
     *
     * @return the context ids
     */
    public List<String> contexts() {
        List<String> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_contexts", null).get("contexts"))) {
            out.add(Json.str(Json.asObject(o), "id"));
        }
        return out;
    }

    /**
     * Switches context, or reads the current one when {@code name} is null.
     *
     * @param name a context from {@link #contexts()}, or null to read the current one
     * @return the context now in force
     */
    public String context(String name) {
        return prose("app_context", name == null ? args() : args("context", name));
    }

    // -- diagnostics -------------------------------------------------------

    /**
     * Checks the environment and returns the report. Needs no device — that
     * is the point of it.
     *
     * @return the report
     */
    public String doctor() { return prose("app_doctor", args()); }

    /**
     * Asks an independent model whether a claim holds in a recording. The
     * model reads only the recording, in a fresh context, and answers with
     * {@code status} (passed, failed or inconclusive), {@code summary} and
     * {@code evidence}. A model's judgment is not proof. This asks Claude
     * through the Anthropic API, which needs a credential, is a paid call, and
     * is not yet measured; {@link #check(String, String, String)} names another.
     *
     * @param claim what should be true, precisely
     * @param record the .zip a trace saved
     * @return the verdict
     */
    public Map<String, Object> check(String claim, String record) {
        return check(claim, record, null);
    }

    /**
     * Asks a named model whether a claim holds in a recording, as
     * {@link #check(String, String)} does.
     *
     * @param claim what should be true, precisely
     * @param record the .zip a trace saved
     * @param model {@code "openai:<name>"} for one served through the
     *     OpenAI-compatible API (Ollama where mobium runs, unless
     *     MOBIUM_AI_BASE_URL names another server); null for Claude
     * @return the verdict
     */
    public Map<String, Object> check(String claim, String record, String model) {
        Map<String, Object> a = args("claim", claim, "record", record);
        if (model != null) {
            a.put("model", model);
        }
        return data("app_check", a);
    }

    /**
     * Reads a recording through the verifier's views. With {@link #verdict}
     * it lets the caller judge a claim itself, with no model credential.
     *
     * @param record the .zip a trace saved
     * @param read summary, calls, call, screen, screenshot or search
     * @param id a call's id for call, screen and screenshot, such as {@code "call@3"}; or null
     * @return the view
     */
    public Map<String, Object> recording(String record, String read, String id) {
        Map<String, Object> a = args("record", record, "read", read);
        if (id != null) {
            a.put("search".equals(read) ? "query" : "id", id);
        }
        return data("app_recording", a);
    }

    /**
     * Gives a verdict on a claim about a recording, held to the verifier's
     * rules: passed or failed needs evidence citing a call the recording
     * holds, by id (call@3).
     *
     * @param claim the claim judged
     * @param record the recording it was judged on
     * @param status passed, failed or inconclusive
     * @param summary the verdict in a sentence or two
     * @param evidence each observation, citing its call
     * @return the verdict as accepted
     */
    public Map<String, Object> verdict(String claim, String record, String status, String summary, String... evidence) {
        java.util.List<Object> ev = new java.util.ArrayList<>();
        for (String e : evidence) {
            ev.add(args("type", "observation", "summary", e));
        }
        return data("app_verdict", args("claim", claim, "record", record, "status", status, "summary", summary, "evidence", ev));
    }

    // -- plumbing ----------------------------------------------------------

    /**
     * Runs any tool by name, for anything this class does not wrap yet, and
     * returns its structured answer.
     *
     * @param tool the tool's name, such as {@code "app_map"}
     * @param arguments the tool's arguments, as its schema names them
     * @return the tool's structured answer
     */
    public Map<String, Object> call(String tool, Map<String, Object> arguments) {
        if (tool == null || tool.isBlank()) throw invalid("a tool name is required");
        return Connection.dataOf(conn.call(tool, arguments));
    }

    /**
     * What {@link Builder#start()} opened: the device, platform and driver.
     *
     * @return the session, or null for an instance from {@link #connect()}
     */
    public Session session() { return session; }

    /**
     * Ends the session on the device and closes the connection. The teardown is the daemon's own: accessibility settings put
     * back, a recording or route stopped, WebViews detached, the device-side
     * server stopped, and the app {@code start()} launched, if any, stopped
     * too. Quitting a session that is not open succeeds, and a second quit --
     * say, try-with-resources closing after an explicit one -- does nothing.
     * A running recording or audio capture is discarded, with a warning on
     * the {@code dev.mobium} logger. A program that exits without quitting or
     * closing has the sessions it started ended for it: mobium sees the client
     * go.
     */
    public void quit() {
        if (quit) return;
        quit = true;
        Map<String, Object> args = new LinkedHashMap<>();
        args.put("action", "end");
        if (session != null) args.put("device", session.device());
        try {
            for (Object what : Json.asArray(data("app_session", args).get("discarded"))) {
                LOG.warning(what + " was discarded, unsaved: stop it before quit() to keep it");
            }
        } finally {
            conn.close();
        }
    }

    /**
     * The sessions open on the daemon.
     *
     * @return each with device, platform and driver
     */
    public List<Map<String, Object>> sessions() {
        List<Map<String, Object>> out = new ArrayList<>();
        for (Object o : Json.asArray(data("app_session", args("action", "status")).get("sessions"))) {
            out.add(Json.asObject(o));
        }
        return out;
    }

    /**
     * Quits an instance from {@link Builder#start()}, whose session was opened
     * for this block; closes one from {@link #connect()}, leaving the session
     * to whoever opened it.
     */
    @Override public void close() {
        if (session != null) quit();
        else if (!quit) conn.close();
    }

    private void act(String tool, Map<String, Object> args) { conn.call(tool, args); }

    /**
     * A tool's arguments, as key-value pairs. Every value passed here is one
     * the tool needs -- optional ones are added only when set -- so a null is
     * the caller's mistake, and it is refused here, naming the argument, as
     * the .NET client does, rather than as Map.of's bare
     * NullPointerException. An array becomes a list, and may not hold a null
     * either.
     */
    private static Map<String, Object> args(Object... pairs) {
        Map<String, Object> m = new LinkedHashMap<>();
        for (int i = 0; i + 1 < pairs.length; i += 2) {
            String key = (String) pairs[i];
            Object value = pairs[i + 1];
            if (value == null) throw invalid(key + " must not be null");
            if (value instanceof Object[]) {
                List<Object> items = new ArrayList<>();
                for (Object o : (Object[]) value) {
                    if (o == null) throw invalid(key + " must not contain null");
                    items.add(o);
                }
                value = items;
            }
            m.put(key, value);
        }
        return m;
    }

    private static InvalidArgumentException invalid(String why) {
        return new InvalidArgumentException(why, "", "", false, Map.of());
    }

    private String prose(String tool, Map<String, Object> args) {
        return Connection.textOf(conn.call(tool, args));
    }

    private Map<String, Object> data(String tool, Map<String, Object> args) {
        return Connection.dataOf(conn.call(tool, args == null ? Map.of() : args));
    }

    private List<Element> elements(String tool, Map<String, Object> args) {
        List<Element> out = new ArrayList<>();
        for (Object o : Json.asArray(data(tool, args).get("elements"))) {
            out.add(Element.from(Json.asObject(o)));
        }
        return out;
    }

    /** Reads a tool that answers with a single element, which may be absent. */
    private Element element(String tool, Map<String, Object> args) {
        Object el = data(tool, new LinkedHashMap<>(args)).get("element");
        return el == null ? null : Element.from(Json.asObject(el));
    }
}
