package agent

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// deviceParam is accepted by every tool that touches a device: it pins the
// call to one serial when more than one emulator is running. It and driver
// are in nearly every schema, so each is a few words there and is explained
// once, in Instructions.
func deviceParam() map[string]interface{} {
	return map[string]interface{}{
		"type":        "string",
		"description": "Serial or UDID. Omit if only one device runs.",
	}
}

// Instructions is what the MCP server says once, when a client connects. Not
// every client passes it to the model, so no schema depends on it.
const Instructions = "Most tools take device and driver, both optional. " +
	"device is a serial or UDID from app_devices, e.g. \"emulator-5554\"; omit it when only one device is running. " +
	"driver is \"uiautomator2\" (the default for Android: fast, installs a server APK on first use), " +
	"\"uiautomator\" (Android: installs nothing, slower, cannot type) or " +
	"\"wda\" (WebDriverAgent: iOS simulators and iPhones); omit it for the device's default."

func withDevice(props map[string]interface{}) map[string]interface{} {
	props["device"] = deviceParam()
	props["driver"] = map[string]interface{}{
		"type":        "string",
		"description": "Omit for the default. wda is iOS; uiautomator cannot type.",
		"enum":        []string{"uiautomator2", "uiautomator", "wda"},
	}
	return props
}

// GetToolSchemas returns the tools an MCP client can call. The CLI dispatches
// through the same names, so a command and a tool can never disagree.
func GetToolSchemas() []Tool {
	roles := uitree.Roles()
	sort.Strings(roles)

	tools := []Tool{
		{
			Name: "app_devices",
			Description: "List running Android emulators and devices and iOS simulators, " +
				"with their serial or UDID, state and model.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_boot",
			Description: "Start an Android emulator by its AVD's name, or an iOS simulator by its name or " +
				"UDID, and wait until it has booted — adb sees it and Android says boot completed, or " +
				"simctl's boot status returns — answering with its serial or UDID. One already running is " +
				"said to be, not started again. An emulator cold-boots, headless unless window is true; its " +
				"output goes to a log under ~/.mobium/emulator. Real phones are not booted: they are " +
				"somebody's.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "An AVD's name (Android), or a simulator's name or UDID (iOS).",
					},
					"window": map[string]interface{}{
						"type":        "boolean",
						"description": "Show the emulator's window, or open the simulator in DeviceHub or Simulator.app. Default false: headless.",
					},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_shutdown",
			Description: "Shut down an emulator or a simulator, after ending this daemon's session on it — " +
				"the order that leaves nothing driving a device that is going away — and wait until it is " +
				"gone. A real phone is refused: it is somebody's.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type": "string",
						"description": "A running emulator's serial or AVD name, or a booted simulator's " +
							"UDID or name.",
					},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_map",
			Description: "Map the actionable elements on the current screen and return them as " +
				"refs (@e1, @e2, ...) with a label and role. Call this before interacting, and " +
				"again after anything that changes the screen — refs are only valid for the " +
				"screen they were taken from. With diff, answer only what changed since the last " +
				"map of this device: what appeared, what went away, and what changed label, " +
				"checked state or place — what an action just did.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"diff": map[string]interface{}{
						"type": "boolean",
						"description": "Answer what changed since the last map of this device instead of " +
							"the whole map. The first map of a session has nothing to compare with, so all of " +
							"it is added, and first is set. Refs are the new map's; a removed element's are gone.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_tap",
			Description: "Tap an element, or click it on a Mac. Give a ref from app_map (\"@e5\"), a locator " +
				"(\"text=Sign In\", \"testid=submit\", \"label=Email\", \"role=button\"), or " +
				"x and y in device pixels. The element is re-resolved immediately before the " +
				"tap, so a ref from a screen that has since changed fails rather than tapping " +
				"the wrong place.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e5\") or a locator (\"text=Sign In\").",
					},
					"x": map[string]interface{}{
						"type":        "integer",
						"description": "X coordinate in device pixels. Use with y, instead of target.",
					},
					"y": map[string]interface{}{
						"type":        "integer",
						"description": "Y coordinate in device pixels. Use with x, instead of target.",
					},
					"double": map[string]interface{}{
						"type": "boolean",
						"description": "Tap twice, or double-click on a Mac: close enough together that the platform " +
							"reads one gesture rather than two taps. Everything else is " +
							"identical, including how the target is resolved. The " +
							"uiautomator dump driver refuses this: it taps one adb call " +
							"at a time and nothing there controls the 40-300ms interval " +
							"the gesture is made of.",
					},
					"fingers": map[string]interface{}{
						"type": "integer",
						"description": "How many fingers tap at once, 1 to 5. Defaults to 1. " +
							"With more, they land side by side about the same point, a " +
							"tenth of the screen width apart, and lift together — a " +
							"two-finger tap, a three-finger tap. On iOS three fingers can " +
							"reach the system instead of the app: three-finger gestures " +
							"are undo, redo, copy and paste there. Not with double.",
					},
					"button": map[string]interface{}{
						"type": "string",
						"description": "\"left\" or \"right\". \"right\" sends a secondary click, which opens a " +
							"context menu: a desktop only. A phone refuses it; app_long_press " +
							"opens a context menu there. Defaults to \"left\". Not with " +
							"double or fingers.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_hover",
			Description: "Rest the pointer on an element without pressing it, to bring up what an " +
				"app shows on hover: a desktop only, since a touch screen has no pointer. The " +
				"element is resolved as app_tap resolves it. What appears stays until the " +
				"pointer moves, so call app_map next to see it.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e5\") or a locator (\"text=Help\").",
					},
					"x": map[string]interface{}{
						"type":        "integer",
						"description": "X coordinate in device pixels. Use with y, instead of target.",
					},
					"y": map[string]interface{}{
						"type":        "integer",
						"description": "Y coordinate in device pixels. Use with x, instead of target.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_drag",
			Description: "Drag and drop: press something, hold until it is picked up, " +
				"carry it, and release. **Not app_swipe with different names** — a swipe " +
				"has no hold at either end, so it flings the list instead of moving the " +
				"item in it. Give from and to as refs or locators, both resolved from one " +
				"snapshot before anything is touched, or all four of x1, y1, x2, y2. It " +
				"reports that the gesture was delivered and where it went; whether the " +
				"drop was accepted is the app's own state, so call app_map again to see " +
				"it. Discards the refs from the last app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"from": map[string]interface{}{
						"type":        "string",
						"description": "A ref or locator for the thing being dragged.",
					},
					"to": map[string]interface{}{
						"type": "string",
						"description": "A ref or locator for where it is going. Given " +
							"together with from.",
					},
					"x1": map[string]interface{}{
						"type":        "integer",
						"description": "Start X in device pixels. Use all four, instead of from/to.",
					},
					"y1": map[string]interface{}{
						"type":        "integer",
						"description": "Start Y in device pixels.",
					},
					"x2": map[string]interface{}{
						"type":        "integer",
						"description": "End X in device pixels.",
					},
					"y2": map[string]interface{}{
						"type":        "integer",
						"description": "End Y in device pixels.",
					},
					"hold_ms": map[string]interface{}{
						"type": "integer",
						"description": "How long to hold at each end, in milliseconds. " +
							"Defaults to 700, above Android's 500ms long-press timeout " +
							"because that is what a drag-to-reorder list arms on. Raise " +
							"it first when a drag picks nothing up.",
					},
					"duration_ms": map[string]interface{}{
						"type": "integer",
						"description": "How long the travel takes, in milliseconds. " +
							"Defaults to 800.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_text",
			Description: "Read text from the screen. With no target, returns everything readable " +
				"in top-to-bottom order; with a ref or locator, returns that element's text.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "Optional ref (\"@e3\") or locator (\"testid=title\").",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_screenshot",
			Description: "Capture the device screen as a PNG. Returns the image, or with path writes it " +
				"to disk. Returned, it is half size by default, a quarter of the tokens; written, the " +
				"whole size. A point read off a half-size image is doubled for app_tap. " +
				"On a desktop it is the front window, and the answer says what to add for its place. " +
				"On a real phone its notifications and system UI are painted black: they are its owner's.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Optional file path to save the PNG to.",
					},
					"size": map[string]interface{}{
						"type": "string",
						"enum": []interface{}{"half", "full"},
						"description": "half: half the width and height, a quarter of the tokens; full: the screen's " +
							"pixels. Defaults to half when the image is returned, full when it is written to path.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_type",
			Description: "Type text into a specific element, after what it already holds; " +
				"app_fill replaces it instead. The element is located on the " +
				"device, so the text goes where you aimed it rather than wherever focus " +
				"happens to be, and quotes, spaces and non-ASCII survive intact. Pass an " +
				"empty string to clear the field. Not on Android's uiautomator dump driver, " +
				"which declines text entry rather than enter it wrong.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e3\") or a locator (\"testid=search\").",
					},
					"text": map[string]interface{}{
						"type":        "string",
						"description": "The text to enter. An empty string clears the field.",
					},
				}),
				"required":             []string{"target", "text"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_fill",
			Description: "Clear a specific element and type text into it, replacing what it " +
				"held — Vibium's fill; app_type adds to it instead. Located, checked and " +
				"typed as app_type is; not on Android's uiautomator dump driver. On a slider, text is " +
				"a position from 0 (the start of its track) to 1 (the end), and the result is " +
				"the value the slider then reports, as map shows it. On Android the track is " +
				"touched at the position and the slider lands there; on iOS the thumb is moved " +
				"as a finger would move it: from either end it lands exactly, from partway it " +
				"can land a step past, so to land exactly there, fill 0 or 1 first. A web page's " +
				"<input type=range> is a slider too, set from the page's own min, max and step, so " +
				"it lands exactly; an ARIA slider (role=slider) is moved there with its arrow keys. " +
				"A thumb the page stops short — another thumb in the way — fails as not_confirmed. " +
				"On an iOS picker wheel, text is one of its values exactly as the wheel shows it, " +
				"and the wheel is turned there and read back.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e3\") or a locator (\"testid=search\").",
					},
					"text": map[string]interface{}{
						"type": "string",
						"description": "The text the field should hold. An empty string clears it. " +
							"For a slider, its position from 0 to 1.",
					},
				}),
				"required":             []string{"target", "text"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_swipe",
			Description: "Swipe the screen. Give a direction (up, down, left, right) to scroll " +
				"across the middle of the screen, or all four of x1/y1/x2/y2 for an exact drag. " +
				"Swiping up scrolls content down, as a finger does. With a target and a direction, " +
				"swipe across that element instead, after the checks app_tap makes — part of the " +
				"way, which reveals a list row's swipe actions without performing the first; map " +
				"again and tap the one you mean.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"direction": map[string]interface{}{
						"type":        "string",
						"description": "Direction to swipe.",
						"enum":        []string{"up", "down", "left", "right"},
					},
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e5\") or a locator, to swipe across in direction.",
					},
					"x1": map[string]interface{}{"type": "integer", "description": "Start X in device pixels."},
					"y1": map[string]interface{}{"type": "integer", "description": "Start Y in device pixels."},
					"x2": map[string]interface{}{"type": "integer", "description": "End X in device pixels."},
					"y2": map[string]interface{}{"type": "integer", "description": "End Y in device pixels."},
					"duration_ms": map[string]interface{}{
						"type": "integer",
						"description": "How long the drag takes. Shorter flings further; " +
							"default 300.",
						"default": 300,
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_long_press",
			Description: "Press and hold an element or a point — the gesture that opens " +
				"context menus and starts drag-and-drop.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e5\") or a locator.",
					},
					"x":           map[string]interface{}{"type": "integer", "description": "X in device pixels, instead of target."},
					"y":           map[string]interface{}{"type": "integer", "description": "Y in device pixels, instead of target."},
					"duration_ms": map[string]interface{}{"type": "integer", "description": "Hold time; default 800.", "default": 800},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_contexts",
			Description: "List the automatable contexts on the device: the native shell plus " +
				"any debuggable WebViews. A hybrid app's web content is only reachable after " +
				"switching into its context with app_context.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           withDevice(map[string]interface{}{}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_context",
			Description: "Switch between the native shell and a WebView, or report the current " +
				"context when called with no argument. While a WebView context is active, " +
				"app_map and app_tap operate on the page's elements; taps are still delivered " +
				"as real touches on the device. A locator there matches what app_map reads of " +
				"the page — text and label an element's accessible name, testid its " +
				"data-testid or id, role its role — and css= takes a CSS selector, with a " +
				"frame's path before it as app_map prints one (\"iframe#f >> button\").",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"context": map[string]interface{}{
						"type": "string",
						"description": "A context id from app_contexts, or \"NATIVE_APP\" to " +
							"return to the native shell. Omit to read the current context.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_launch",
			Description: "Bring an app to the foreground, starting it if it is not running. " +
				"Refs from the previous screen are discarded, so call app_map afterwards. Launch " +
				"options start it afresh: launch arguments and environment on iOS; an activity, " +
				"action, data and extras on Android, which can also time the launch. A platform's " +
				"options are refused on the other.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type": "string",
						"description": "Package name on Android (\"com.example.shop\") or bundle " +
							"id on iOS (\"com.example.Shop\").",
					},
					"gray_box": map[string]interface{}{
						"type": "boolean",
						"description": "Launch the app with Mobium's gray-box library turned on (on iOS the " +
							"-MobiumGrayBox launch argument; on Android the MobiumGrayBox intent extra, the app " +
							"started afresh), so the app says in the device log when it is " +
							"busy and every action waits for it to be idle before finding its target — work " +
							"the screen does not show included. Needs an app built with the library; one " +
							"without it launches normally and the result says it did not answer. Not with " +
							"hit_test.",
					},
					"fresh": map[string]interface{}{
						"type":        "boolean",
						"description": "Stop the app first, so it starts as a new process: a cold start.",
					},
					"arguments": map[string]interface{}{
						"type":  "array",
						"items": map[string]interface{}{"type": "string"},
						"description": "iOS: launch arguments, as ProcessInfo reads them — \"-UseStagingAPI\", " +
							"or \"-key\" then \"value\" for UserDefaults. The app starts afresh.",
					},
					"environment": map[string]interface{}{
						"type":                 "object",
						"additionalProperties": map[string]interface{}{"type": "string"},
						"description": "iOS: launch environment variables. The session's time zone wins over " +
							"a TZ given here. The app starts afresh.",
					},
					"activity": map[string]interface{}{
						"type": "string",
						"description": "Android: the activity to start, \".CartActivity\" or a full class name, " +
							"instead of the launcher's. One the app does not export is refused.",
					},
					"action": map[string]interface{}{
						"type":        "string",
						"description": "Android: the intent's action.",
					},
					"data": map[string]interface{}{
						"type":        "string",
						"description": "Android: the intent's data URI.",
					},
					"extras": map[string]interface{}{
						"type": "object",
						"description": "Android: intent extras. A string is --es, true/false --ez, a whole " +
							"number --ei (--el beyond an int), any other number --ef. The app starts afresh.",
					},
					"timed": map[string]interface{}{
						"type": "boolean",
						"description": "Android: report how long the activity took to draw its first frame, " +
							"and whether the start was COLD, WARM or HOT (am start -W); IN_FRONT when the " +
							"app was already in front and nothing started. With fresh, a cold start. Refused " +
							"on iOS, where nothing reports the first frame.",
					},
					"hit_test": map[string]interface{}{
						"type": "boolean",
						"description": "iOS simulator only: load the hit probe into the app as it " +
							"launches, so every action on an element in it — tap, long press, check — " +
							"first asks UIKit where the touch goes, in under a millisecond, and is " +
							"refused as app_hit_test refuses when it would land elsewhere, an overlay " +
							"hidden from accessibility included. Kept for the session's own relaunches " +
							"of the app, for a language or a time zone. A real iPhone refuses: the " +
							"probe would have to listen on its network; call app_hit_test there instead.",
					},
				}),
				"required":             []string{"app"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_terminate",
			Description: "Stop a running app. Useful between flows, to start from a known " +
				"state rather than wherever the last one left off.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Package name on Android or bundle id on iOS.",
					},
				}),
				"required":             []string{"app"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_install",
			Description: "Install an app from a local .apk (Android), or on iOS a .app bundle, an .ipa, " +
				"or a .zip that holds one .app at its top level or under Payload/. " +
				"On Android it grants every runtime permission the app declares unless grant is " +
				"false, so its first launch asks for nothing; iOS grants none. granted_all in the " +
				"answer says which happened.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Local path to the .apk, .app, .ipa or .zip.",
					},
					"content": map[string]interface{}{
						"type": "string",
						"description": "The app itself, base64, instead of a path: a .apk, .ipa or .zip, or " +
							"a .app directory as a .tar.gz. For a daemon on another machine; the CLI " +
							"and pipe send it from a path.",
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "With content: the file's name, such as \"app.apk\" or \"MobiumApp.app.tar.gz\".",
					},
					"grant": map[string]interface{}{
						"type": "boolean",
						"description": "Android: false installs without granting runtime permissions, " +
							"so permission prompts can be tested. A copy already installed keeps " +
							"what it was granted, so uninstall it first. Default true. Elsewhere " +
							"installs grant nothing, and true is refused.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_open_url",
			Description: "Open a URL or deep link on the device — the quickest way to reach a " +
				"specific screen without tapping through to it.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"url": map[string]interface{}{
						"type":        "string",
						"description": "A URL or app deep link, e.g. \"myapp://cart\".",
					},
					"app": map[string]interface{}{
						"type": "string",
						"description": "The package or bundle id to give the link to. No other app can take " +
							"it, and under an app limit no guess at the device's choice is needed. On iOS " +
							"the app gets a web link as a URL, not as a universal link.",
					},
				}),
				"required":             []string{"url"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_current",
			Description: "Report the app currently in the foreground, as a package name or " +
				"bundle id. Use it to confirm that a tap opened what you expected.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           withDevice(map[string]interface{}{}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_wait_for",
			Description: "Wait until an element appears, disappears, shows particular text, or " +
				"reaches a state — enabled, checked, selected, focused, holding a value — then return. Use this instead of sleeping after an action that takes time — a " +
				"login, a network fetch, a screen transition. On success the screen is remapped, " +
				"so the element it waited for already has a ref and can be tapped straight away. " +
				"If the condition never holds the call fails, saying what the screen showed " +
				"instead.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e5\") or a locator (\"text=Welcome\").",
					},
					"condition": map[string]interface{}{
						"type": "string",
						"description": "\"visible\" (default) waits for it to be on screen, " +
							"\"hidden\" waits for it to go away — a spinner, say — " +
							"\"text\" waits until it contains the text given below, " +
							"\"value\" until a field holds exactly that text (\"\" for empty; " +
							"a password field is refused, since its value is never read), " +
							"\"enabled\" or \"disabled\" waits for a control to be one or " +
							"the other — a Submit the app enables once a form is valid — " +
							"\"checked\" or \"unchecked\" for a checkbox, radio or switch, " +
							"\"selected\" or \"unselected\" for what the platform marks selected — a tab, " +
							"a segment, an option drawn as a button — " +
							"\"focused\" for a field to have keyboard focus, and \"count\" until the " +
							"locator matches count elements on screen. not inverts any of them.",
						"enum": waitConditions,
					},
					"not": map[string]interface{}{
						"type": "boolean",
						"description": "Wait for the opposite of the condition: with \"text\", for the " +
							"text to change; with \"checked\", for it to come unchecked.",
					},
					"exact": map[string]interface{}{
						"type":        "boolean",
						"description": "With condition \"text\", match the whole text rather than a part.",
					},
					"count": map[string]interface{}{
						"type":        "integer",
						"description": "With condition \"count\", how many elements the locator must match on screen.",
					},
					"text": map[string]interface{}{
						"type": "string",
						"description": "The text to wait for: required by condition \"text\", " +
							"and by \"value\", where \"\" waits for an empty field. Unused otherwise.",
					},
					"timeout_ms": map[string]interface{}{
						"type": "integer",
						"description": "How long to wait before failing, in milliseconds. " +
							"Default 10000, maximum 120000.",
					},
				}),
				"required":             []string{"target"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_scroll_to",
			Description: "Scroll until an element is on screen — all of it, when it fits — then return it with a ref. " +
				"Use it for anything below the fold — app_map only sees what is currently " +
				"visible. app_tap, app_type and app_long_press already scroll to a target " +
				"that is not on screen, so call this directly only when you want to see the " +
				"element without acting on it, or want to scroll up. **The direction is " +
				"yours to give and there is no sensible default for the axis**: nothing " +
				"in the hierarchy says which way a container scrolls — Android clips " +
				"child bounds to the parent, so a horizontal pager and a vertical list " +
				"are indistinguishable from outside. Swiping the wrong way is not a " +
				"no-op; if it navigates instead of scrolling, mobium notices after one " +
				"swipe and says so. It swipes at most fifteen times a call; a list longer " +
				"than that is reached by calling it again, which goes on from where it " +
				"stopped. Inside a WebView the page scrolls a ref into view itself, and " +
				"no direction is needed.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e5\") or a locator (\"text=Sign out\").",
					},
					"direction": map[string]interface{}{
						"type": "string",
						"description": "Which way to look: \"down\" (default) or \"up\" for a " +
							"list, \"right\" or \"left\" for a pager or carousel.",
						"enum": []string{"down", "up", "left", "right"},
					},
				}),
				"required":             []string{"target"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_grant",
			Description: "Grant an app's permissions up front, so a first-launch permission " +
				"dialog never appears to block the flow. \"all\" grants everything the app " +
				"declares. Names are cross-platform (" + strings.Join(PermissionNames(), ", ") +
				"); a platform name like \"android.permission.CAMERA\" also works. On Android " +
				"the result is verified by reading the permission state back, because `pm grant` " +
				"reports success for permissions the app never declared.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Package name on Android or bundle id on iOS.",
					},
					"permissions": map[string]interface{}{
						"type":        "array",
						"items":       map[string]interface{}{"type": "string"},
						"description": "Permission names, or [\"all\"].",
					},
				}),
				"required":             []string{"app", "permissions"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_revoke",
			Description: "Deny an app's permissions, to test how it behaves without them. " +
				"Takes the same names as app_grant.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Package name on Android or bundle id on iOS.",
					},
					"permissions": map[string]interface{}{
						"type":        "array",
						"items":       map[string]interface{}{"type": "string"},
						"description": "Permission names, or [\"all\"].",
					},
				}),
				"required":             []string{"app", "permissions"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_reset_permissions",
			Description: "Put permissions back to asking, so the app prompts again on next " +
				"use. Name an app to reset only that app's — on Android every runtime permission " +
				"it declares is revoked and the person's answers cleared, including the \"don't " +
				"ask again\" that two denials leave, and each is read back; one the system or a " +
				"device policy fixed is kept and named. Revoking a granted permission on Android " +
				"stops the app, as it does from Settings. Omit the app to reset every app on the " +
				"device.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type": "string",
						"description": "Package name on Android or bundle id on iOS, to reset " +
							"only that app. Omit to reset every app.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_eval",
			Description: "Run a JavaScript expression in the current WebView and return its " +
				"value as a string. Needs a WebView context — switch with app_context first. " +
				"Objects come back as JSON. This is the escape hatch for anything app_map and " +
				"app_text do not cover, and the way to ask a page a question directly rather " +
				"than inferring the answer from what is on screen.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"expression": map[string]interface{}{
						"type":        "string",
						"description": "A JavaScript expression, e.g. \"document.title\".",
					},
				}),
				"required":             []string{"expression"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_cookies",
			Description: "Read, set or clear the current WebView's cookies — the ones its page's URL is sent, " +
				"HttpOnly ones included, which document.cookie cannot see. Vibium's cookies command, on a " +
				"WebView: needs a web context, so switch with app_context first. \"get\" (the default) lists " +
				"them; \"set\" sets each of cookies and reads the store back, so one the browser accepted and " +
				"stored expired is reported, not claimed; \"clear\" deletes them all, or those called name. " +
				"An Android app's WebViews share one cookie store, so a cookie set here is set for all of them.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"get", "set", "clear"},
						"description": "get (default), set or clear.",
					},
					"cookies": map[string]interface{}{
						"type":        "array",
						"description": "With set: the cookies to set.",
						"items": map[string]interface{}{
							"type": "object",
							"properties": map[string]interface{}{
								"name":     map[string]interface{}{"type": "string"},
								"value":    map[string]interface{}{"type": "string"},
								"domain":   map[string]interface{}{"type": "string", "description": "Defaults to the page's host."},
								"path":     map[string]interface{}{"type": "string", "description": "Defaults to /."},
								"expires":  map[string]interface{}{"type": "number", "description": "Seconds since the epoch; omit for a session cookie."},
								"httpOnly": map[string]interface{}{"type": "boolean"},
								"secure":   map[string]interface{}{"type": "boolean"},
								"sameSite": map[string]interface{}{"type": "string", "enum": []string{"Strict", "Lax", "None"}},
							},
							"required":             []string{"name", "value"},
							"additionalProperties": false,
						},
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "With clear: delete only the cookies with this name.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_storage",
			Description: "Save, restore or clear the current WebView's storage state: its cookies and its " +
				"origin's localStorage and sessionStorage, in the shape Vibium saves — " +
				"{cookies, origins: [{origin, localStorage, sessionStorage}]} — so a state saved by one " +
				"restores in the other. Vibium's storage command, on a WebView: switch with app_context first. " +
				"\"get\" (the default) answers the state; \"restore\" sets its cookies and writes each origin's " +
				"storage only into a page on that origin, saying which it skipped; \"clear\" empties all three. " +
				"Every write is read back. A page with no origin of its own — an app's inline HTML, about:blank " +
				"— cannot hold storage, and is refused as that.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"get", "restore", "clear"},
						"description": "get (default), restore or clear.",
					},
					"state": map[string]interface{}{
						"type":        "object",
						"description": "With restore: a storage state, as get answers it.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_logs",
			Description: "Read a log: the current WebView's console, or the device's own log " +
				"(logcat on Android, the unified log on an iOS simulator, and on a real iPhone " +
				"what the session has captured since it started — a phone keeps no history). " +
				"**With no source it " +
				"follows the context** — the page's console in a WebView, the device log on the " +
				"native shell. **Each read reports what arrived since the last one**, so " +
				"\"nothing was logged during this step\" is assertable. The console includes " +
				"uncaught errors and unhandled promise rejections. Capture starts when the " +
				"context is entered, and from then on at the start of every page the WebView " +
				"loads, so what a page logs or throws while loading, or after a link, is kept. " +
				"The device log's first read returns the most recent lines, " +
				"since there is no earlier read to continue from; a read narrowed by app or " +
				"level leaves the rest unread. For why an app died, app_crashes is the record " +
				"that survives — the log is a ring that noise overruns.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"source": map[string]interface{}{
						"type":        "string",
						"description": "Which log. Omit to follow the context.",
						"enum":        []string{"webview", "device"},
					},
					"level": map[string]interface{}{
						"type": "string",
						"description": "Only entries at exactly this level. Omit for all. A console " +
							"uses log/info/warn/error/debug; the device log " +
							"verbose/debug/info/warn/error/fatal.",
						"enum": []string{"log", "verbose", "debug", "info", "warn", "error", "fatal"},
					},
					"app": map[string]interface{}{
						"type": "string",
						"description": "Device log only: keep one app's lines, by package or bundle id. " +
							"Filtered by app rather than process, so a crash and the restart after " +
							"it are both kept. The system's own lines about the app are kept too — " +
							"system_server's on Android (\"ANR in <app>\"), runningboardd's on iOS " +
							"(\"termination reported by launchd\") — since those say it died or hung.",
					},
					"lines": map[string]interface{}{
						"type":        "integer",
						"description": "Device log only: the most recent lines to return, at most.",
						"default":     100,
						"minimum":     1,
						"maximum":     maxLogLines,
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_record",
			Description: "Record the screen to a video: start, stop with a path to save it, or omit the " +
				"action to ask whether a recording is running. The saved file is checked by what it " +
				"holds — its frame count and duration, read from its own header — and a recorder that " +
				"could not finish is reported, not saved as if it had. Android records a frame only " +
				"when the screen changes, so a still screen is one frame; that is not a failure. One " +
				"recording per device; ending the session finishes and discards it. A recording stops " +
				"itself at 30 minutes and keeps its video for the stop to save. A real iPhone " +
				"records WebDriverAgent's screen stream, about ten frames a second at full size. " +
				"On a real phone a screenshot has its notifications and system UI blacked out, " +
				"but a recording cannot be: it does not start over them, and a banner that " +
				"arrives later is recorded.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"description": "start or stop. Omit to ask whether a recording is running.",
						"enum":        []string{"start", "stop"},
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Where to save the video, on stop — an .mp4 on this machine.",
					},
					"return_data": map[string]interface{}{
						"type": "boolean",
						"description": "On stop without a path: return the video, base64, instead of " +
							"saving it — for a daemon on another machine; the CLI and pipe ask for it " +
							"and save it where the caller said.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_audio",
			Description: "Capture what the device plays: start, stop with a path to save it as a WAV, or " +
				"omit the action to ask whether a capture is running. Stop answers with a timeline — " +
				"when there was sound and when silence, to a tenth of a second, and each sound's pitch " +
				"and level — and with what interrupted the app: a call muting it, a ringtone, alarm or " +
				"notification sounding over it, read from Android's audio service. Assert on sound, " +
				"silence and pitch, not level: the result gives the media volume, and at its lowest a " +
				"playing app is silence. Everything the device played is in the sound, the system's " +
				"too: with touch sounds on, a tap is a tenth of a second of it. An Android emulator " +
				"captures the sound; an iOS simulator captures the app's own sound alone, through a " +
				"tap on the Mac that needs macOS's System Audio Recording allowed for what runs " +
				"mobium, and says when the app never opened audio; an Android phone, whose sound " +
				"nothing outside it hears, records only the interruptions; an iPhone is refused. One " +
				"capture per device; ending the session discards it.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"description": "start or stop. Omit to ask whether a capture is running.",
						"enum":        []string{"start", "stop"},
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Where to save the audio, on stop — a .wav on this machine.",
					},
					"app": map[string]interface{}{
						"type": "string",
						"description": "On start: the app whose interruptions to report, by package — " +
							"a call muting it, a ringtone, alarm or notification over it. Default: the " +
							"app in front.",
					},
					"expect": map[string]interface{}{
						"type": "array",
						"description": "On stop: the sounds the capture must hold, in order — each a " +
							"pitch, 0 for a sound with no one pitch, with an optional length; [] is " +
							"silence. A sound of ignore_ms or less on its own does not count; short ones " +
							"that run on into each other do. A capture that " +
							"holds anything else fails as not_confirmed, saying what was heard, and " +
							"is still saved.",
						"items": map[string]interface{}{
							"type": "object",
							"properties": map[string]interface{}{
								"hz":     map[string]interface{}{"type": "number", "minimum": 0, "description": "The pitch, or 0 for a sound with no one pitch."},
								"min_ms": map[string]interface{}{"type": "integer", "minimum": 0, "description": "The shortest it may last."},
								"max_ms": map[string]interface{}{"type": "integer", "minimum": 0, "description": "The longest it may last."},
							},
							"required":             []string{"hz"},
							"additionalProperties": false,
						},
					},
					"ignore_ms": map[string]interface{}{
						"type":        "integer",
						"minimum":     0,
						"default":     200,
						"description": "With expect: sounds this short or shorter do not count — a tap's own click is 100.",
					},
					"return_data": map[string]interface{}{
						"type": "boolean",
						"description": "On stop without a path: return the WAV, base64, instead of " +
							"saving it — for a daemon on another machine; the CLI and pipe ask for it " +
							"and save it where the caller said.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_trace",
			Description: "Record a session as a trace: start, then every call on this device is a step — " +
				"before and after, the point an action touched, a failure's error — and after each the " +
				"screen, with the map's elements drawn over it; stop with a path saves a zip in " +
				"Vibium's record format, which player.vibium.dev opens. Omit the " +
				"action to ask whether one is running. A password is not recorded, only its length; " +
				"other typed text is, in the call's result and the screen after it. On a real phone the screenshots are its owner's screen; screenshots false keeps " +
				"none. One trace per device; ending the session discards it.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"description": "start or stop. Omit to ask whether a trace is running.",
						"enum":        []string{"start", "stop"},
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "On start: the trace's title, as the viewers show it.",
					},
					"screenshots": map[string]interface{}{
						"type":        "boolean",
						"description": "On start: keep the screen after each call. Default true.",
					},
					"maps": map[string]interface{}{
						"type":        "boolean",
						"description": "On start: draw the map's elements over each screenshot. Default true.",
					},
					"path": map[string]interface{}{
						"type":        "string",
						"description": "On stop: where to save the trace, a .zip on this machine.",
					},
					"return_data": map[string]interface{}{
						"type": "boolean",
						"description": "On stop without a path: return the zip, base64, instead of saving " +
							"it — for a daemon on another machine; the CLI and pipe ask for it and save it " +
							"where the caller said.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_keyboard",
			Description: "The soft keyboard: whether it is up and which field has focus, typing at that " +
				"field's cursor, pressing a named key, or hiding it. For the field nothing names — one " +
				"that took focus by itself, the next field after enter — where app_type needs a target. " +
				"Typing is confirmed by reading the field back, and retried on iOS, which drops " +
				"keystrokes; a password field's value is never shown. A key is reported as sent, " +
				"since what it does is the app's to decide. Hiding is confirmed; on an iPhone, whose " +
				"keyboard has no hide key, it is refused when the app offers no way, with the one " +
				"that usually works.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"text": map[string]interface{}{
						"type":        "string",
						"description": "Type this at the cursor of the field that has focus.",
					},
					"key": map[string]interface{}{
						"type":        "string",
						"description": "Press a named key, after any text.",
						"enum":        []string{"enter", "delete", "space"},
					},
					"hide": map[string]interface{}{
						"type":        "boolean",
						"description": "Hide the keyboard. Cannot be combined with text or key.",
						"default":     false,
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_crashes",
			Description: "The crashes the device recorded — Java exceptions, native signals and " +
				"apps that stopped responding — newest first, with the line worth reading first. " +
				"Pass an id from the list to read one report in full; an ANR's leads with its " +
				"reason and the stuck main thread. Android rate-limits crash records per app, so " +
				"an app that crashed many times in a few minutes may crash again and add nothing — " +
				"the next record says how many were dropped. Not drained: a crash is a " +
				"record, kept across reboots until it ages out, so asking twice shows it twice. " +
				"Android reads dropbox; an iOS simulator reads the Mac's crash reports for that " +
				"simulator, and a real iPhone its own, over USB.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Only this app's crashes, by package or bundle id.",
					},
					"id": map[string]interface{}{
						"type":        "string",
						"description": "Read this report in full, e.g. \"data_app_crash@1790357773461\".",
					},
					"limit": map[string]interface{}{
						"type":        "integer",
						"description": "The newest reports to list, at most.",
						"default":     20,
						"minimum":     1,
						"maximum":     maxCrashLimit,
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_notifications",
			Description: "Read the notification shade, post a notification to it, or open " +
				"it. Reading is how you assert an app posted what it should. Posting is an " +
				"interruption arriving from elsewhere, and is confirmed by reading the shade " +
				"back — `cmd notification post` prints what it thinks it built and says " +
				"nothing about whether the system accepted it. Opening the shade is what " +
				"makes a notification tappable: until then it is not on screen and app_map " +
				"cannot see it. Opening or closing the shade discards the refs from the last " +
				"app_map, since it covers the app. Newest first; on Android each says when it " +
				"was posted (posted_ms), and the result gives the device's clock (now_ms).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"text": map[string]interface{}{
						"type":        "string",
						"description": "Body of a notification to post. Omit to only read.",
					},
					"title": map[string]interface{}{
						"type":        "string",
						"description": "Title of the notification to post. Defaults to \"Mobium\".",
					},
					"tag": map[string]interface{}{
						"type":        "string",
						"description": "Tag identifying the posted notification. Defaults to \"mobium\".",
					},
					"shade": map[string]interface{}{
						"type":        "string",
						"description": "\"open\" to pull the shade down so notifications can be tapped, \"close\" to dismiss it.",
						"enum":        []string{"open", "close"},
					},
					"app": map[string]interface{}{
						"type": "string",
						"description": "Read only this package's or bundle id's notifications. " +
							"Required on a real Android phone, whose shade is its owner's; " +
							"com.android.shell is the package of ones posted here.",
					},
					"wait_for": map[string]interface{}{
						"type": "string",
						"description": "Wait until a notification's title or text contains this, and return " +
							"that notification. A banner is not in the screen's tree on Android, and a silent " +
							"notification shows none, so this is how to wait for one the app posts.",
					},
					"since_ms": map[string]interface{}{
						"type": "integer",
						"description": "Only notifications posted at or after this time on the device's clock, " +
							"in milliseconds since the epoch: pass the now_ms of a read before the action, so " +
							"an older notification with the same text does not count. Android only.",
					},
					"timeout_ms": map[string]interface{}{
						"type":        "integer",
						"description": "With wait_for, how long to wait before failing, in milliseconds. Default 10000, maximum 120000.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_toasts",
			Description: "Read Android's system toasts, or wait for one. A system toast is " +
				"drawn in a window the screen's tree does not hold, so app_text, app_find " +
				"and app_wait_for cannot see it; a toast or snackbar the app draws itself " +
				"is ordinary text on the screen, and those are what read it. A toast is " +
				"gone in 2 to 3.5 seconds: given text, this waits for a toast holding it, " +
				"so call it straight after the action that raises one. Lists the toast on " +
				"screen first, then any queued behind it. A toast with a view of its own " +
				"has no text to read and is not listed. iOS has no system toasts.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"text": map[string]interface{}{
						"type": "string",
						"description": "Wait until a toast's text contains this, and return that toast. " +
							"Omit to read the toasts up now.",
					},
					"app": map[string]interface{}{
						"type": "string",
						"description": "Read only this package's toasts. Required on a real Android phone, " +
							"whose toasts are its owner's.",
					},
					"timeout_ms": map[string]interface{}{
						"type":        "integer",
						"description": "With text, how long to wait before failing, in milliseconds. Default 5000, maximum 120000.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_call",
			Description: "Simulate an incoming call: \"ring\", then \"accept\" or \"hang\". " +
				"Interruption is where mobile apps fail and desktop software does not — a " +
				"call mid-form, state lost on resume, a callback that never fires — and none " +
				"of it can be provoked by tapping. **Emulator only**: a real phone cannot be " +
				"made to ring from outside, which is a property of phones, and mobium says so " +
				"rather than failing obscurely. Confirmed against the device's telephony " +
				"state, not the console's acknowledgement. Discards the refs from the last " +
				"app_map, since a call takes over the screen.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"description": "\"ring\" (default), \"accept\" or \"hang\".",
						"enum":        []string{"ring", "accept", "hang"},
					},
					"number": map[string]interface{}{
						"type":        "string",
						"description": "Calling number. Defaults to 5551234.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_sms",
			Description: "Deliver a simulated text message, to see what an app does when one " +
				"arrives mid-flow. **Emulator only**, for the same reason as app_call. " +
				"Discards the refs from the last app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"text": map[string]interface{}{
						"type":        "string",
						"description": "The message body.",
					},
					"from": map[string]interface{}{
						"type":        "string",
						"description": "Sender number. Defaults to 5551234.",
					},
				}),
				"required":             []string{"text"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_timezone",
			Description: "Read the device timezone, or change it. Unlike app_call this works " +
				"on real hardware. A clock that jumps a zone mid-session breaks scheduling, " +
				"caching and anything that stored a local timestamp, which is why time-based " +
				"interruptions are worth testing. Takes an IANA name such as \"Asia/Tokyo\". " +
				"Confirmed by reading it back — an unknown zone name is accepted and ignored, " +
				"so the check is the only thing that makes the answer worth anything. iOS has no " +
				"device time zone that can be set from outside, so there it is the session's: every " +
				"app Mobium launches gets it as TZ, the app in front is launched again in it, and " +
				"setting the device's own zone ends it; an unknown zone is refused.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"timezone": map[string]interface{}{
						"type":        "string",
						"description": "An IANA zone, e.g. \"Asia/Tokyo\". Omit to read.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_zoom",
			Description: "Pinch two fingers apart or together, about an element or the " +
				"middle of the screen. **It reports that the gesture was delivered and " +
				"nothing more.** Neither platform puts a zoom level in the " +
				"accessibility hierarchy, so unlike app_set there is no state to read " +
				"back — confirming a zoom means asking the thing that was zoomed, and a " +
				"WebView can answer with visualViewport.scale through app_eval. " +
				"Pinching about the wrong point scales the right amount in the wrong " +
				"place, so pass a target when one matters. A direction pinches by a " +
				"default amount; `from` and `to` say exactly how far the fingers " +
				"travel, the way app_swipe takes either a direction or coordinates. Discards the refs from the " +
				"last app_map, since anything on screen may now be a different size.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"direction": map[string]interface{}{
						"type":        "string",
						"description": "\"in\" (default) to zoom in, \"out\" to zoom out.",
						"enum":        []string{"in", "out"},
					},
					"target": map[string]interface{}{
						"type": "string",
						"description": "A ref or locator to pinch about. Defaults to the " +
							"middle of the screen.",
					},
					"from": map[string]interface{}{
						"type": "integer",
						"description": "Half the distance between the fingers at the " +
							"start, in device pixels. Give with `to` instead of a " +
							"direction, for a pinch of a particular size — one sized to " +
							"an element, or deliberately small.",
					},
					"to": map[string]interface{}{
						"type": "integer",
						"description": "Half the distance between the fingers at the end. " +
							"Larger than `from` zooms in, smaller zooms out. **Keep the " +
							"difference above about 100 device pixels**: a shorter travel " +
							"is below the platform's own threshold and is ignored — " +
							"measured, 50px of travel left the scale unchanged and 100px " +
							"moved it to 1.42.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_rotate",
			Description: "Turn two fingers about an element or the middle of the screen. " +
				"Positive degrees are clockwise. **It reports that the gesture was " +
				"delivered and nothing more**, and this is harder to confirm than a " +
				"zoom: nothing in either accessibility hierarchy reports a rotation, " +
				"and there is no WebView property to ask either — a page has to compute " +
				"the angle from raw touch events itself. The fingers are stepped around " +
				"the arc rather than moved straight to the end, because a straight move " +
				"is a chord and the platform reads it as a pinch with some rotation " +
				"attached. Discards the refs from the last app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"degrees": map[string]interface{}{
						"type":        "number",
						"description": "How far to turn, positive clockwise. Defaults to 90.",
					},
					"target": map[string]interface{}{
						"type": "string",
						"description": "A ref or locator to turn about. Defaults to the " +
							"middle of the screen.",
					},
					"radius": map[string]interface{}{
						"type": "integer",
						"description": "How far each finger sits from the center, in " +
							"device pixels. Defaults to 200.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_press_tap",
			Description: "Press and tap: one finger holds an element while a second finger " +
				"taps another, and the first lifts only after the second has. The " +
				"gesture behind \"hold this, tap that\" — adding to a selection, a " +
				"modifier held while choosing. Give hold and tap as refs or locators, " +
				"resolved before anything touches the screen, or x1,y1 (hold) and " +
				"x2,y2 (tap). **It reports that the gesture was delivered**: what it " +
				"means is the app's decision, so call app_map again to see it. " +
				"**Android 15 and earlier only**: on iOS, XCTest adds a zero-length " +
				"touch at the second finger's target at the start of the gesture, " +
				"so WebDriverAgent refuses; on Android 16 and later UiAutomator2 gives " +
				"the second finger its own down time, Android rejects the rest of " +
				"the gesture and then every injected touch, so it refuses too. " +
				"Discards the refs from the last app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"hold": map[string]interface{}{
						"type":        "string",
						"description": "A ref or locator for what the first finger holds.",
					},
					"tap": map[string]interface{}{
						"type":        "string",
						"description": "A ref or locator for what the second finger taps.",
					},
					"x1": map[string]interface{}{"type": "integer", "description": "Held point, X in device pixels. Instead of hold."},
					"y1": map[string]interface{}{"type": "integer", "description": "Held point, Y in device pixels."},
					"x2": map[string]interface{}{"type": "integer", "description": "Tapped point, X in device pixels. Instead of tap."},
					"y2": map[string]interface{}{"type": "integer", "description": "Tapped point, Y in device pixels."},
					"lead_ms": map[string]interface{}{
						"type": "integer",
						"description": "How long the first finger rests before the second " +
							"taps, in milliseconds. Defaults to 300 — under Android's 500ms " +
							"long-press timeout, so the held element does not open its own " +
							"menu first. Raise it for an app that wants a long press.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_press_drag",
			Description: "Press and drag: one finger holds an element while a second finger " +
				"drags from one place to another, and the first lifts only after the " +
				"second has. Not app_drag, which is one finger carrying something; here " +
				"the held finger anchors and the other moves. Give hold, from and to as " +
				"refs or locators, or x1,y1 (hold), x2,y2 (from) and x3,y3 (to). **It " +
				"reports that the gesture was delivered**: call app_map again to see " +
				"what it did. **Android 15 and earlier only**, for app_press_tap's reasons. Discards " +
				"the refs from the last app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"hold": map[string]interface{}{
						"type":        "string",
						"description": "A ref or locator for what the first finger holds.",
					},
					"from": map[string]interface{}{
						"type":        "string",
						"description": "A ref or locator where the second finger lands.",
					},
					"to": map[string]interface{}{
						"type":        "string",
						"description": "A ref or locator where the second finger lifts.",
					},
					"x1": map[string]interface{}{"type": "integer", "description": "Held point, X in device pixels. Instead of hold."},
					"y1": map[string]interface{}{"type": "integer", "description": "Held point, Y in device pixels."},
					"x2": map[string]interface{}{"type": "integer", "description": "Second finger's start, X. Instead of from."},
					"y2": map[string]interface{}{"type": "integer", "description": "Second finger's start, Y."},
					"x3": map[string]interface{}{"type": "integer", "description": "Second finger's end, X. Instead of to."},
					"y3": map[string]interface{}{"type": "integer", "description": "Second finger's end, Y."},
					"lead_ms": map[string]interface{}{
						"type": "integer",
						"description": "How long the first finger rests before the second " +
							"lands, in milliseconds. Defaults to 300, under Android's " +
							"long-press timeout.",
					},
					"duration_ms": map[string]interface{}{
						"type":        "integer",
						"description": "How long the second finger's travel takes, in milliseconds. Defaults to 600.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_set",
			Description: "Put a checkbox or switch into a state, rather than toggling " +
				"whatever it is in. **Idempotent**: asking for a state it is already " +
				"in does nothing and says so, which is what makes it safe to call " +
				"without reading first. That is the difference from app_tap — tapping " +
				"a checkbox flips it, so reaching a known state with tap means read, " +
				"compare, tap, read again, on every checkbox. Refuses anything with no " +
				"checked state rather than tapping it and calling it checked, and " +
				"refuses to uncheck a radio button, which is not a thing a radio does: " +
				"a group is cleared by choosing a different member. The tap is " +
				"confirmed by reading the state back, so a control that did not " +
				"respond is reported rather than assumed. Inside a WebView it reads " +
				"the page's own state — an input's checked, or aria-checked — and " +
				"takes a ref from that context's app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e2\") or a locator (\"testid=terms\").",
					},
					"value": map[string]interface{}{
						"type":        "boolean",
						"description": "The state to put it in: true checked or on, false unchecked or off. Defaults to true.",
					},
				}),
				"required":             []string{"target"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_alert",
			Description: "Read a system dialog, or answer it. " +
				"A permission prompt is **not part of the app** — it is another " +
				"process's window, and app_current reports that process while one is " +
				"up. With no action it reports whether a dialog is up, what it says " +
				"and its buttons, in the order it shows them; finding none is an " +
				"answer rather than an error. " +
				"**accept and dismiss mean yes and no, so they answer only a dialog of " +
				"one or two buttons** — the two-button permission prompts, where " +
				"accept grants and dismiss denies, and an alert's confirm and cancel. " +
				"They need no knowledge of what the buttons say, so they work in any " +
				"language. A dialog of three or more is refused, naming its buttons: " +
				"there more than one may mean yes — iOS's location prompt has Allow " +
				"Once and Allow While Using App, Android's camera and location prompts " +
				"While using the app and Only this time — and on iOS accept pressed the " +
				"cancel button, which iOS moves to the bottom. **button presses one by " +
				"its caption or its position from 1**, on any dialog, an app's own " +
				"included; a caption matches in any case and with straight or curly " +
				"quotes. Every answer says in pressed which button it pressed. An " +
				"Apple TV has no touch, so there every answer is refused naming the " +
				"remote: move focus with the D-pad and press select. " +
				"Answering discards the refs from the last app_map, since they named " +
				"a screen with a dialog over it.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"description": "\"accept\" (yes) or \"dismiss\" (no) on a dialog of one or two buttons, or omitted to read.",
						"enum":        []string{"accept", "dismiss", "read"},
					},
					"button": map[string]interface{}{
						"type": "string",
						"description": "Press this button instead of accepting or dismissing: " +
							"its caption, as a read lists it, or its position from 1 in " +
							"that order. Not with action.",
					},
					"text": map[string]interface{}{
						"type": "string",
						"description": "Text to type into a prompt's field, sent before " +
							"any action so one call can fill and confirm. A plain alert " +
							"has no field and the platform says so.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_clipboard",
			Description: "Read the device clipboard, or write it by passing text. " +
				"**The platforms are not symmetric.** iOS reads and writes through " +
				"simctl, and on a real iPhone through Xcode 27.1's devicectl, so a write is " +
				"confirmed by reading it back. A phone's clipboard is its owner's, and what it " +
				"held before a write is not put back. Android can only " +
				"write: on Android 10 and later reading the clipboard requires the " +
				"requesting app to have focus, and the UiAutomator2 server has no " +
				"activity of its own, so it answers with an empty string however full " +
				"the clipboard is. Reporting that as \"empty\" would be a different " +
				"claim and usually a false one, so the read refuses there instead. To " +
				"check an Android write, paste into a field and read the field.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"text": map[string]interface{}{
						"type":        "string",
						"description": "Text to put on the clipboard. Omit to read it.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_location",
			Description: "Read where the device believes it is, or place it somewhere. " +
				"Takes latitude and longitude, or clear to stop pretending. " +
				"**The two platforms answer different numbers of questions and this says " +
				"which.** Android sets through a test provider and reads the position back " +
				"tagged as injected, so a set can be confirmed — and it works on real " +
				"hardware, which `adb emu geo fix` does not. iOS sets through simctl, and on " +
				"a real iPhone through Xcode 27.1's devicectl, and cannot be read at all: " +
				"neither has a get, so there the answer confirms the request was accepted and " +
				"nothing more; a phone's is cleared when the session ends. Reading a position back is only evidence a set took because the reply " +
				"also says the fix was injected: a device holds its last position across " +
				"boots, so asking for a place it already was would otherwise look identical " +
				"to success. Pass waypoints or gpx to move along a route instead: the " +
				"simulator or iPhone interpolates one itself, while on Android the daemon steps a " +
				"test provider once a second because the platform has no route command.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"latitude": map[string]interface{}{
						"type":        "number",
						"description": "Degrees, -90 to 90. Give longitude too.",
					},
					"longitude": map[string]interface{}{
						"type":        "number",
						"description": "Degrees, -180 to 180. Give latitude too.",
					},
					"clear": map[string]interface{}{
						"type": "boolean",
						"description": "Remove the injected position so the device reports " +
							"its own again. Also stops a running route.",
					},
					"waypoints": map[string]interface{}{
						"type": "array",
						"description": "Two or more [latitude, longitude] pairs to move " +
							"along over time, interpolated between. \"lat,lon\" strings " +
							"are accepted too.",
						"items": map[string]interface{}{},
					},
					"gpx": map[string]interface{}{
						"type": "string",
						"description": "Path to a GPX file to follow instead of waypoints. " +
							"Track points are used first, then route points, then loose " +
							"waypoints.",
					},
					"gpx_data": map[string]interface{}{
						"type": "string",
						"description": "A GPX document's content, instead of gpx's path — for a daemon " +
							"on another machine; the CLI and pipe send it from a path.",
					},
					"speed": map[string]interface{}{
						"type":        "number",
						"description": "Meters per second along a route. Default 15.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_press",
			Description: "Press a hardware button. On Android: \"back\", \"home\", " +
				"\"recents\", \"volume-up\", \"volume-down\"; a remote's D-pad, " +
				"\"dpad-up\", \"dpad-down\", \"dpad-left\", \"dpad-right\" and \"select\"; " +
				"and its media keys, \"play-pause\", \"stop\", \"next\", \"previous\", " +
				"\"rewind\", \"fast-forward\". **The D-pad is how a TV is driven**: a " +
				"D-pad press says where focus went, or that it did not move, and select " +
				"activates what has focus. iOS has none of them. **back is primary " +
				"navigation on Android** — an app that opened a detail screen expects it, " +
				"and no amount of tapping substitutes. iOS has no back button by design, " +
				"and mobium refuses back there rather than sending an edge swipe in its " +
				"place. **gesture: true** asks for back as the finger gives it — a swipe " +
				"in from the left edge — on both platforms: on iOS it starts in the " +
				"navigation bar, since a list row with swipe actions takes the swipe for " +
				"itself; on Android it is refused where the device navigates with " +
				"buttons, because an edge swipe is not back there. **Back says what it " +
				"did**: whether it left the app and what is in front now, and on iOS " +
				"what the navigation bar says — the difference between going back a " +
				"screen and closing the app. Home reports the launcher coming forward. " +
				"**On a Mac, keys presses a key or a shortcut** instead of a button: " +
				"\"escape\", \"cmd+shift+r\". Keys are sent, not confirmed: what a " +
				"shortcut does is the app's. A phone refuses keys; type text with " +
				"app_type. Any press can move the screen, so the refs from the last " +
				"app_map are discarded; map again before acting.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"button": map[string]interface{}{
						"type":        "string",
						"description": "Which button. Refused with the list of what this platform has. Not with keys.",
						"enum": []string{"back", "home", "recents", "volume-up", "volume-down",
							"dpad-up", "dpad-down", "dpad-left", "dpad-right", "select",
							"play-pause", "stop", "next", "previous", "rewind", "fast-forward"},
					},
					"keys": map[string]interface{}{
						"type": "string",
						"description": "On a Mac, a key to press instead of a button: a named key " +
							"(escape, return, tab, space, delete, up, down, left, right, page-up, " +
							"page-down, home, end, f1 to f12) or one character, after modifiers " +
							"joined by + (cmd, shift, option, ctrl) — \"cmd+shift+r\", \"cmd+,\". " +
							"Not with button.",
					},
					"gesture": map[string]interface{}{
						"type": "boolean",
						"description": "Back only: a swipe in from the left edge instead of the key. " +
							"The way to test what predictive back or an iOS navigation stack does; " +
							"refused on an Android device using button navigation.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_lock",
			Description: "Read whether the screen is locked, or lock and unlock it. A state " +
				"rather than a power-button press: power is a toggle, so asking for it twice " +
				"leaves the device where it started and you cannot tell which way it went. " +
				"Both directions are confirmed by reading the device back. A device with a " +
				"PIN, pattern or password cannot be unlocked from outside and says so rather " +
				"than reporting success, except an emulator with mobium's PIN, which mobium types " +
				"on its lock screen, as the first unlock after a boot needs. Locking discards the refs from the last app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"state": map[string]interface{}{
						"type":        "string",
						"description": "\"lock\" or \"unlock\". Omit to read.",
						"enum":        []string{"lock", "unlock"},
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_session",
			Description: "Start or end the session on a device. Every other tool opens a session on first use, so this is never required; " +
				"it is for putting the slow first start — installing UiAutomator2, building " +
				"WebDriverAgent on an iPhone — where you asked for it, and for ending one " +
				"device's session without stopping the daemon. \"start\" opens it (or keeps " +
				"one already open, reported as reused) and, given an app, launches it fresh — " +
				"stopped first if it was running, so the session begins at the " +
				"app's first screen; its data is kept — and waits for it to be in front. Its answer's lacks names each " +
				"capability the device does not have, and why. \"end\" closes it with the daemon's own teardown: " +
				"accessibility settings put back, a recording or route stopped, WebViews " +
				"detached, the device-side server stopped, and the device's refs and dialog " +
				"rules forgotten — and the app start launched, if it did, is stopped; apps it " +
				"did not launch are left alone. A browser restores its tabs when it next " +
				"launches, so on Android the tabs app_open_url opened in it are closed " +
				"first; Safari's cannot be closed from outside. Ending a session that is " +
				"not open succeeds and says so. " +
				"\"status\", or no action, lists the sessions open.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type":        "string",
						"description": "\"start\", \"end\" or \"status\". Omit to read the status.",
						"enum":        []string{"start", "end", "status"},
					},
					"platform": map[string]interface{}{
						"type": "string",
						"description": "\"android\", \"ios\", \"macos\" or \"windows\". With start, \"ios\" picks " +
							"wda, and \"macos\" and \"windows\" their own drivers, so a driver need not be named.",
						"enum": []string{"android", "ios", "macos", "windows"},
					},
					"app": map[string]interface{}{
						"type":        "string",
						"description": "With start: a package name or bundle id to launch fresh once the session is up — stopped first if running, data kept.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_locale",
			Description: "Read or set the language one app runs in. Per app, not for the " +
				"device: it is reversible, immediate, and it is the question actually being " +
				"asked. Call with just an app to read; pass a language tag such as \"ja-JP\" " +
				"to pin it, or \"device\" (or an empty string) to follow the device again. Android 13+. " +
				"What is confirmed is that the device stored the tag — whether the app has " +
				"a translation for it is not something Android reports, so check the screen. " +
				"Changing it invalidates the refs from the previous screen, and the app has " +
				"to be relaunched to re-render.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Package name, e.g. \"com.example.shop\".",
					},
					"locale": map[string]interface{}{
						"type": "string",
						"description": "A BCP-47 tag such as \"ja-JP\", or several separated " +
							"by commas in order of preference. \"device\", or an empty string, clears the pin. " +
							"Omit to read.",
					},
				}),
				"required":             []string{"app"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_orientation",
			Description: "Read which way the screen is turned, or turn it. Call with no " +
				"argument to read — the answer says both the orientation and whether it is " +
				"pinned, because a screen that happens to be portrait can rotate under you. " +
				"A rotation re-lays out every screen, so a layout that only exists in " +
				"landscape is one nothing has tested. Setting an orientation pins it; " +
				"\"auto\" hands it back to the sensor. Changing it invalidates the refs " +
				"from the previous screen, because bounds do not survive a rotation. An " +
				"activity that locks its own orientation cannot be turned from outside, and " +
				"that is refused, the request taken back so the next app does not open turned. " +
				"For the session: when it ends, the orientation — and on Android the rotation " +
				"lock, which a turn sets — goes back as the session found it. On a real iPhone " +
				"the turn goes through Xcode 27.1's devicectl. iOS's rotation lock cannot be read: " +
				"a phone's Rotation Lock refuses a turn as a portrait-only app does, and the refusal names both.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"orientation": map[string]interface{}{
						"type": "string",
						"description": "\"portrait\", \"landscape\", \"portrait-reverse\", " +
							"\"landscape-reverse\", or \"auto\" to follow the sensor. " +
							"Omit to read. Not \"left\"/\"right\": the two platforms " +
							"disagree about which landscape is which.",
						"enum": []string{"portrait", "landscape", "portrait-reverse",
							"landscape-reverse", "auto"},
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_screen",
			Description: "Read the screen, or make an Android device pretend to be a " +
				"different one, and optionally report what is wrong with the layout at " +
				"that size. A flow that works on the screen you happen to have is a flow " +
				"tested once. Call with no argument to read. Pass a profile to apply it, " +
				"or \"reset\" to put the device back — an override is a state left on the " +
				"device and it outlives this session, so reset when done. Applying a " +
				"profile invalidates the refs from the previous screen, because nothing " +
				"is where it was. On iOS the screen is fixed when the simulator is " +
				"created and cannot be changed while it runs, so this reads only and says " +
				"which simulator to boot instead. With inspect=true it also reports " +
				"overflow, touch targets below the platform minimum, text the platform " +
				"truncated, and tappable elements with nothing to announce — each naming " +
				"the element and the measurement.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"profile": map[string]interface{}{
						"type": "string",
						"description": "A screen profile to apply (Android only), or " +
							"\"reset\" to restore the physical screen. Omit to read. " +
							"The answer always lists the profiles this platform knows.",
					},
					"inspect": map[string]interface{}{
						"type": "boolean",
						"description": "Also report layout findings at this screen. " +
							"Note that a touch-target finding can be wrong about a " +
							"working screen: Android's TouchDelegate enlarges a tap " +
							"area without changing the element's bounds, so treat " +
							"those as worth looking at rather than as defects.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_appearance",
			Description: "Read the device's light/dark setting, or change it. Call with no " +
				"argument to read. Dark mode renders every screen differently and is where " +
				"contrast and hard-coded colors break, so it is worth checking a flow in " +
				"both. Android also accepts \"auto\"; iOS does not and says so. On a real iPhone " +
				"it is set through Xcode 27.1's devicectl and put back when the session ends; on a simulator " +
				"and Android it stays as set. " +
				"Changing it invalidates the refs from the previous screen.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"appearance": map[string]interface{}{
						"type": "string",
						"description": "\"light\", \"dark\", or \"auto\" (Android only). " +
							"Omit to read the current setting.",
						"enum": []string{"light", "dark", "auto"},
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_accessibility",
			Description: "Read the device's accessibility settings, or change one for the rest of the " +
				"session: reduce_motion, bold_text, increase_contrast, reduce_transparency, " +
				"button_shapes, differentiate_without_color, invert_colors, grayscale, and text size — " +
				"text_size, a named category, on iOS, and text_scale, a number, on Android — and " +
				"screen_reader: TalkBack on Android, VoiceOver on an iPhone on iOS 27, confirmed by the " +
				"platform reporting it on (TalkBack bound with touch exploration), refused on a simulator. " +
				"Call with no " +
				"argument to read them all, with a setting to read one, and with a setting and a value " +
				"to change it; each change is confirmed by reading it back and put back exactly as it " +
				"was when the session ends. Settings a platform lacks are refused with the reason. On a " +
				"real iPhone, reduce_motion, increase_contrast, reduce_transparency and text_size are " +
				"read and set through Xcode 27.1's devicectl; the other switches, and these with an " +
				"older Xcode, through the Settings app, about ten seconds each, and the app that was in " +
				"front is brought back. Changing one invalidates the refs from the previous screen.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"setting": map[string]interface{}{
						"type":        "string",
						"description": "Which setting. Omit to read them all.",
						"enum": []string{"reduce_motion", "bold_text", "increase_contrast", "reduce_transparency",
							"button_shapes", "differentiate_without_color", "invert_colors", "grayscale",
							"text_size", "text_scale", "screen_reader"},
					},
					"value": map[string]interface{}{
						"type": "string",
						"description": "\"on\" or \"off\" for a switch; a category such as \"accessibility-large\" " +
							"for text_size; a number such as \"1.3\" for text_scale. Omit to read.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_list_apps",
			Description: "List the apps installed on the device, with their id, version and " +
				"whether they came with the platform. By default only apps someone installed, " +
				"which is nearly always the question — a stock Android emulator ships about " +
				"240 system packages.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"system": map[string]interface{}{
						"type":        "boolean",
						"description": "Include the platform's own apps as well.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_uninstall",
			Description: "Remove an app from the device. Verified by listing afterwards, " +
				"because `adb uninstall` reports success when it has only removed the updates " +
				"to a system app.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Package name on Android or bundle id on iOS.",
					},
				}),
				"required":             []string{"app"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_dialogs",
			Description: "Declare how to answer a dialog, so an action that meets it carries on: " +
				"when a dialog whose text contains `when` is in the way of a tap, a type or " +
				"any action with a target, the button captioned `press` is pressed, the " +
				"dialog is confirmed gone, and the action continues — and its result says " +
				"which dialog was answered. For dialogs that arrive on their own schedule, " +
				"such as iOS's Save Password after a login. A rule names the button rather " +
				"than accept or dismiss, because which button those press differs by " +
				"platform and by dialog (accept on a three-button iOS alert pressed Cancel). " +
				"On an Apple TV, which has no touch, the button is reached with the remote's " +
				"D-pad and pressed with select. " +
				"Captions match ignoring case. A rule whose button the dialog does not have " +
				"is refused, listing the buttons it does have. With neither argument it " +
				"lists the rules; clear removes them. Rules last for the daemon, per device. " +
				"The share sheet is not a dialog to the platforms' alert detection, so no " +
				"rule answers it.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"when": map[string]interface{}{
						"type":        "string",
						"description": "Text the dialog contains, ignoring case: its title or message.",
					},
					"press": map[string]interface{}{
						"type":        "string",
						"description": "The caption of the button to press, ignoring case.",
					},
					"clear": map[string]interface{}{
						"type":        "boolean",
						"description": "Remove every rule for this device.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_source",
			Description: "The raw hierarchy, as the device-side server sent it: UiAutomator2's or " +
				"uiautomator's XML on Android, WebDriverAgent's on iOS, and in a WebView context " +
				"the page's current markup: the page source. app_map is what " +
				"to act on — it hands out refs and leaves out what cannot be acted on; this is " +
				"for when map leaves out the thing you need to see. Password fields have their " +
				"contents hidden, keeping the length. Geometry is in the platform's units: " +
				"pixels on Android, but POINTS on iOS, where map, taps and screenshots are in " +
				"pixels — multiply by the answer's scale. Never tap coordinates read from it. A source " +
				"over 256KB is refused, not cut: save it with path, or read the screen with app_map.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "Save the source to this file on this machine, whatever its size, instead of returning it.",
					},
					"return_data": map[string]interface{}{
						"type": "boolean",
						"description": "Set by the CLI and pipe to save the source where the caller said: the whole " +
							"source comes back, whatever its size. Dropped from an agent's call over MCP.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_clear_data",
			Description: "Delete an app's data and leave it installed — the state of a fresh " +
				"install, without reinstalling. The app is stopped first. Android runs `pm clear`, " +
				"which also revokes the runtime permissions the user granted; iOS simulators delete " +
				"the app's preferences and empty its data container, and leave privacy grants and " +
				"the keychain as they were. The answer says what was read back empty and what was " +
				"kept. A real iPhone cannot clear in place: given the app's bundle as path, it " +
				"uninstalls the app and installs it again, which empties its data container, read " +
				"back, and resets its privacy permissions, which nothing outside the app can read. " +
				"Without a path a phone refuses, and with one any other device does.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Package name on Android or bundle id on iOS.",
					},
					"path": map[string]interface{}{
						"type": "string",
						"description": "A real iPhone only: the app's own .app or .ipa, reinstalled as the " +
							"reset. Its bundle id must be the app's.",
					},
					"content": map[string]interface{}{
						"type": "string",
						"description": "The bundle itself, base64, instead of a path: an .ipa, or a .app " +
							"as a .tar.gz. Sent by the CLI and pipe when the daemon's disk is not the caller's.",
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "With content: the file's name, such as \"MobiumApp.app.tar.gz\".",
					},
				}),
				"required":             []string{"app"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_upload",
			Description: "Put a file from this machine where the device keeps downloads, so an app's file picker " +
				"finds it: Android's shared Download folder, or on iOS an app's own Documents folder, which the " +
				"Files app shows under On My iPhone. Android's picker reads MediaStore rather than the folder, so " +
				"the file is indexed and read back there, and on a real iPhone its bytes are read back and " +
				"compared; the answer says how it was confirmed. Upload a file for a test that picks one; download what an app saved. " +
				"**With device_path**, a file or a whole folder goes to a path you name instead: on Android an " +
				"absolute shell path (/sdcard/..., /data/local/tmp/...), or with app a path in that app's private " +
				"data — a debuggable build only, as Android allows; on iOS a path in the app's data container " +
				"(Documents/..., Library/..., tmp/...). Every file's size is read back at the far end.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"path": map[string]interface{}{
						"type":        "string",
						"description": "The file on this machine to upload — or, with device_path, a folder.",
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "The name to give it on the device — a name, not a path. Defaults to the file's own.",
					},
					"device_path": map[string]interface{}{
						"type": "string",
						"description": "Where on the device the file or folder goes, in full. Android: absolute, or " +
							"with app relative to that app's data folder. iOS: relative to the app's data container.",
					},
					"app": map[string]interface{}{
						"type": "string",
						"description": "iOS: the bundle id whose Documents — or, with device_path, whose data " +
							"container — it goes to. Defaults to the app in front. Android: with device_path, the " +
							"package whose private data the path is in; otherwise ignored, Android having one " +
							"Download folder for every app.",
					},
					"content": map[string]interface{}{
						"type": "string",
						"description": "The file itself, base64, instead of a path — for a daemon on another machine; " +
							"give name with it. The CLI and pipe send it from a path.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_download",
			Description: "Bring back a file from where the device keeps downloads — Android's shared Download " +
				"folder, or on iOS an app's own Documents — to check what an app saved. With no name, lists what " +
				"the folder holds. With a path, saves it there; without one, the file comes back in the answer, " +
				"base64. The copy's size is read back against the device's, a real iPhone's included. **With " +
				"device_path**, a file or a whole folder comes back from a path you name instead — the same paths " +
				"app_upload takes — and a folder comes back only to a path on this machine that does not exist yet.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "The file's name in the folder. Omit to list the folder.",
					},
					"device_path": map[string]interface{}{
						"type": "string",
						"description": "A file or folder on the device to bring back, in full — instead of name. " +
							"Android: absolute, or with app relative to that app's data folder. iOS: relative to " +
							"the app's data container.",
					},
					"path": map[string]interface{}{
						"type": "string",
						"description": "Where to save it on this machine. Omit to have a file in the answer, base64; " +
							"a folder needs a path that does not exist yet.",
					},
					"app": map[string]interface{}{
						"type": "string",
						"description": "iOS: the bundle id whose Documents — or, with device_path, whose data " +
							"container — to read. Defaults to the app in front. Android: with device_path, the " +
							"package whose private data the path is in; otherwise ignored.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_batch",
			Description: "Run several tools in order, on one device, in one call — a known " +
				"sequence such as tap, type, tap, without a round trip for each. Every step is " +
				"the call it would be on its own: {\"name\": a tool, \"arguments\": what that " +
				"tool takes}, resolving its target against a fresh snapshot and waiting as usual. " +
				"Every step is checked before the first runs — an unknown tool, or an argument " +
				"its tool does not take, refuses the whole batch with nothing done. It **stops " +
				"at the first failure**, which is reported with that step's own error code, its " +
				"number, and what ran before it; nothing after it runs, because the screen the " +
				"next step expected is not the one it would meet. The answer lists each step's " +
				"text and data in order. The device is the batch's: give it here, not per step. " +
				"A screenshot with no path comes back as an image after the text. Use it for " +
				"steps whose outcome you do not " +
				"need to see before choosing the next. A ref means what the last app_map said " +
				"when its step runs, and an app_map step inside the batch replaces them, so " +
				"after one prefer locators (\"text=Sign in\") to refs.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"steps": map[string]interface{}{
						"type":        "array",
						"description": "The calls to make, in order.",
						"minItems":    1,
						"maxItems":    MaxBatchSteps,
						"items": map[string]interface{}{
							"type": "object",
							"properties": map[string]interface{}{
								"name": map[string]interface{}{
									"type":        "string",
									"description": "A tool, e.g. \"app_tap\".",
								},
								"arguments": map[string]interface{}{
									"type":        "object",
									"description": "That tool's arguments, as it would take them called alone, without device or driver.",
								},
							},
							"required":             []string{"name"},
							"additionalProperties": false,
						},
					},
				}),
				"required":             []string{"steps"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_battery",
			Description: "Read the battery: level in percent, whether it is charging, " +
				"discharging, not charging or full, and on Android what it is plugged into. " +
				"An iOS simulator has no battery and says so rather than giving a number.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           withDevice(map[string]interface{}{}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_time",
			Description: "What time the device thinks it is, in its own zone — what a " +
				"clock-dependent screen shows, and what a test of scheduling or a timezone " +
				"change checks against. A phone and an emulator read their own clock; an iOS " +
				"simulator has none and reads the Mac's, and says so. To change the zone, " +
				"app_timezone.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           withDevice(map[string]interface{}{}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_shake",
			Description: "Shake the device — what shake-to-undo, shake-to-report and a debug " +
				"menu listen for. An iOS simulator is sent the shake its Device menu sends, " +
				"which UIKit delivers as a motion event; an Android emulator's accelerometer is " +
				"swung side to side for about 1.5s and put back at rest, which an app's shake " +
				"detector sees as a shake. Whether the app reacts is its detector's business: " +
				"check the screen after. A real phone refuses — nothing outside it can move its " +
				"sensors.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           withDevice(map[string]interface{}{}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_audit",
			Description: "Run the platform's own accessibility audit on the screen in front. On iOS it is " +
				"Apple's, XCUITest's performAccessibilityAudit through WebDriverAgent (iOS 17 and later), on a " +
				"simulator or a real iPhone: hit regions too small to touch, contrast, labels that repeat their " +
				"traits, Dynamic Type, clipped text. Each finding has its type, Apple's summary and sentence, " +
				"the element, a locator for it when it has a test id or a label, and its bounds in device " +
				"pixels, as map's are. It audits only what is on screen. Its hit-region rule is Apple's own and " +
				"far below the 44pt design guideline — a 24x25pt target passed it — so app_screen with inspect, " +
				"which checks 44pt, can name what this does not. On Android, which has no audit a tool outside the app " +
				"can run, it is Mobium's checks on the hierarchy under the Accessibility Test Framework's names: " +
				"TouchTargetSize (48dp), SpeakableTextPresent, DuplicateSpeakableText, DuplicateClickableBounds, " +
				"RedundantDescription and EditableContentDesc, and LabelInName (WCAG 2.5.3): a control whose " +
				"description leaves out the words it shows, which a person using speech says. Contrast is not " +
				"checked, and `unchecked` says so.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           withDevice(map[string]interface{}{}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_speech",
			Description: "What the screen reader says — VoiceOver on a real iPhone (iOS 27, a runner built by Xcode " +
				"27), TalkBack on Android. With nothing else, the sentence for the element its cursor is on; with " +
				"`target`, the cursor is put on that element first; with `walk`, it moves forward in the screen " +
				"reader's own order, a swipe right at a time, until it goes no further, comes back round, or `limit` " +
				"moves are made. Each sentence is beside the element it was said about, with its locator and whether " +
				"map lists it — a heading or a status line is spoken and not listed. It answers what map cannot: the " +
				"order a screen reader user meets things in, what a control's state and hint sound like, and " +
				"whether a status is spoken at all. The screen reader must be on (app_accessibility screen_reader " +
				"on). TalkBack is moved with a USB keyboard Android makes for the call and read from its log, which " +
				"holds what it says only with TalkBack's Developer settings, Log output level, at VERBOSE. A " +
				"sentence about a password field is not shown. A simulator's runner cannot reach VoiceOver and is " +
				"refused. With `listen`, it hears what an action makes the screen reader say: start, act, stop.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "An element to put the screen reader's cursor on first (\"@e5\" or a locator). On iOS a touch, as a VoiceOver user's; on Android the cursor is moved forward until it is there.",
					},
					"walk": map[string]interface{}{
						"type":        "boolean",
						"description": "Move forward through the screen, reporting each sentence.",
					},
					"limit": map[string]interface{}{
						"type":        "integer",
						"description": "How many moves a walk makes at most, or putting the cursor on target takes on Android. Default 40, at most 200.",
					},
					"listen": map[string]interface{}{
						"type": "string",
						"enum": []string{"start", "stop"},
						"description": "Listen to what the screen reader says while you act: \"start\" before the action, \"stop\" after, " +
							"which waits for quiet and answers with every sentence said since, each with its cause — the cursor " +
							"moving, an announcement, or a change on screen such as a live region's. On an iPhone, what VoiceOver " +
							"said, asked every quarter second, with no cause.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_assistant",
			Description: "Ask the platform's assistant in typed text, and report what came back: Gemini or " +
				"Google Assistant on Android, opened with the assist key, its field typed into and sent; Siri on a " +
				"real iPhone. It waits for an app to come forward or the answer to settle, closes the assistant's " +
				"panel if it is still up (back on Android, Home on an iPhone), and answers with the text the " +
				"assistant showed and the app in front. The request is typed, never spoken, and `typed` says so. " +
				"For testing an app through the assistant: whether the task was done is for the app to show, so " +
				"`app` names the app expected to come forward and `reached` says whether it did. A request that " +
				"acts for the device's owner — a call, a message, a purchase — is refused without `app`. A " +
				"simulator's Siri answers nothing and a TV's assistant listens only through its remote: both are " +
				"refused. Google Assistant signed out cannot open an app it does not know, and its calculator " +
				"card has no text to read.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"request": map[string]interface{}{
						"type":        "string",
						"description": "What to ask, as a person would type it, such as \"Open Clock\".",
					},
					"app": map[string]interface{}{
						"type":        "string",
						"description": "The app expected to come forward, by package or bundle id; reports whether it did.",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Seconds to wait for an app or an answer. Default 15.",
					},
				}),
				"required":             []string{"request"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_hit_test",
			Description: "Ask the platform's own hit test, below accessibility, whether a touch at " +
				"the point app_tap would use reaches the target — and if not, what it would reach. " +
				"The accessibility tree, and XCTest's hittable, leave out a view hidden from " +
				"accessibility, so a tap under such an overlay lands on it while every check passes; " +
				"UIKit's hitTest:withEvent: does not. Fails, as app_tap does, when the touch would " +
				"go elsewhere, naming the receiver and whether accessibility can see it. iOS only, " +
				"and opt-in: it attaches lldb to the app, which stops it for about two seconds on a " +
				"simulator, where a small probe built from source is loaded on first use, and about " +
				"nine on a real iPhone, where the probe is evaluated as an expression and the app must " +
				"be built for development (get-task-allow), as one installed from Xcode is. Android needs " +
				"none — its tree lists what accessibility hides.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"target": map[string]interface{}{
						"type":        "string",
						"description": "A ref from app_map (\"@e5\") or a locator (\"testid=submit\")",
					},
				}),
				"required":             []string{"target"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_hook",
			Description: "Call a hook the app registered with Mobium's gray-box library, by name, and " +
				"return what it answered — sign in, seed data, raise a toast: state set up without " +
				"walking the UI. Needs the app launched with gray_box. The call is written into a " +
				"field the library adds only in a gray-box launch and the answer read from the device " +
				"log; it waits for the app to be idle first, and a hook's own work counts as busy. On " +
				"iOS the call is typed, about 16 ms a character. An unknown name is refused, naming " +
				"the hooks the app registered; a hook that throws is reported with its message.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"hook": map[string]interface{}{
						"type":        "string",
						"description": "The hook's name, as the app registered it (\"signIn\")",
					},
					"args": map[string]interface{}{
						"type":        "array",
						"items":       map[string]interface{}{"type": "string"},
						"description": "Arguments for the hook, as strings, in order",
					},
					"timeout_ms": map[string]interface{}{
						"type":        "integer",
						"description": "How long to wait for the app's answer (default 15000)",
					},
				}),
				"required":             []string{"hook"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_biometric",
			Description: "Biometrics on an emulator or simulator: read whether a face or finger is " +
				"enrolled, enroll or unenroll one, and present a matching (match) or non-matching " +
				"(nomatch) one to a prompt that is up. An iOS simulator is a Face ID or a Touch ID " +
				"model, by its device type; an Android emulator has a fingerprint, and enrolling " +
				"walks Settings' own enrollment — setting a PIN of 1111 first when the emulator has " +
				"no screen lock, since Android enrolls none without one; unenroll removes both. " +
				"reset restarts an emulator's fingerprint driver, which counts failed touches and " +
				"lengthens the cooldown after each until it restarts, and checks mobium's PIN, which " +
				"clears Android's count of failures in a row (the fifth locks the device); it is refused while an app's " +
				"prompt is up, and needs root (a Google APIs image). A simulator has no count to reset. " +
				"match and nomatch report what the device made of it, read back: accepted, not " +
				"recognized, failed (the prompt gave up) or locked out — and are refused when no prompt or lock screen is " +
				"asking, rather than sent to nothing. Whether the app signed in is the app's to " +
				"show: check the screen after. A real phone refuses — nothing outside it can " +
				"present a finger or a face — except to an app's gray box: an app built with " +
				"MOBIUM_GRAYBOX_BIOMETRICS=1 and launched with gray_box signs in through " +
				"GrayBox.authenticate, and match, nomatch and cancel answer that sign-in in the app " +
				"(the third nomatch locks out). Such an answer says through: gray box — the phone's " +
				"own Face ID or fingerprint sensor is never presented anything.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"action": map[string]interface{}{
						"type": "string",
						"enum": []string{"status", "enroll", "unenroll", "reset", "match", "nomatch", "cancel"},
						"description": "status (the default) reads; enroll and unenroll set the " +
							"enrollment; reset gives an emulator's sensor fresh counts of failures; match and nomatch present a face or finger to the prompt; " +
							"cancel ends a gray-box sign-in on a phone as its Cancel button would",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_network",
			Description: "Read or set the device's network conditions: offline, latency, " +
				"bandwidth and an HTTP proxy. With no arguments, reports what is in place, read from the device. " +
				"offline switches airplane mode and waits for the device to lose, or regain, its " +
				"network — on an emulator and on a real Android phone. latency_ms, download_kbps " +
				"and upload_kbps shape the device's traffic on an emulator (they need root, which " +
				"a phone does not give); together they replace any shaping set before, and an " +
				"omitted one is no limit. proxy points the device's HTTP proxy at host:port, on " +
				"any Android device, and an empty one takes it off; a proxy on 127.0.0.1 or " +
				"localhost is this machine's, through adb reverse, so a proxy listening here needs " +
				"no address on the network. It is the device's whole HTTP, read by apps that use " +
				"the system proxy — not Flutter's, which ignores it. reset removes the shaping and " +
				"the proxy and turns airplane mode off. " +
				"Whatever is set is read back, and the end of the session puts the network back " +
				"as it found it. iOS refuses: nothing outside it controls its network.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"offline": map[string]interface{}{
						"type":        "boolean",
						"description": "true for airplane mode, false to come back online.",
					},
					"latency_ms": map[string]interface{}{
						"type":        "integer",
						"description": "Milliseconds added to every round trip, 0 to 10000. Emulator only.",
					},
					"download_kbps": map[string]interface{}{
						"type":        "integer",
						"description": "Download limit in kilobits a second; 0 or omitted is none. Emulator only.",
					},
					"upload_kbps": map[string]interface{}{
						"type":        "integer",
						"description": "Upload limit in kilobits a second; 0 or omitted is none. Emulator only.",
					},
					"proxy": map[string]interface{}{
						"type": "string",
						"description": "The device's HTTP proxy, host:port such as 127.0.0.1:8888; " +
							"empty takes it off. Android only.",
					},
					"reset": map[string]interface{}{
						"type":        "boolean",
						"description": "Remove the shaping and the proxy and turn airplane mode off. Takes nothing else.",
					},
				}),
				"additionalProperties": false,
			},
		},
		{
			Name: "app_state",
			Description: "What state one app is in: not_installed, not_running, background or " +
				"foreground — for any app, where app_current names only the one in front. In " +
				"front means the app owns what is on screen: under its own permission prompt it " +
				"is still in front, and covered_by names the prompt's process, which is what " +
				"app_current would report. On iOS a background app also says whether it is " +
				"suspended; Android has nothing that says, so it does not claim either.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"app": map[string]interface{}{
						"type":        "string",
						"description": "Package name on Android or bundle id on iOS.",
					},
				}),
				"required":             []string{"app"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_background",
			Description: "Send the app in front to the background for a number of seconds, then " +
				"bring the same app back — resumed where it was, not relaunched — and confirm it " +
				"is in front again. This is how a resume path is tested: what the app does when " +
				"it comes back. Android presses Home, confirms the app left, waits, and brings " +
				"its task to the front; iOS uses XCTest's own. Refuses if the app is not in " +
				"front. At most 180 seconds; for longer, app_press home and app_launch it later.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"seconds": map[string]interface{}{
						"type":        "number",
						"description": "How long it stays in the background, more than 0 and at most 180.",
					},
					"app": map[string]interface{}{
						"type":        "string",
						"description": "The app to send away, which must be in front. Defaults to the one in front.",
					},
				}),
				"required":             []string{"seconds"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_doctor",
			Description: "Check that the environment mobium needs is present, and say what is " +
				"wrong with it. Needs no device — its whole job is to be runnable when nothing " +
				"works yet. Run it first when a command fails for a reason that does not make " +
				"sense; several of the toolchain's own errors name the wrong cause.",
			InputSchema: map[string]interface{}{
				"type":                 "object",
				"properties":           map[string]interface{}{},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_check",
			Description: "Check a claim about a recorded session: a model with a fresh context — none of " +
				"yours — reads the recording (each call, its result or error, and the screen and screenshot " +
				"after it) through read-only tools, and answers passed, failed or inconclusive with the " +
				"observations it rests on. Inconclusive means the recording cannot settle it; nothing missing " +
				"is taken for success. A model's judgment is not proof: keep deterministic assertions " +
				"(app_wait_for) for what can be asserted directly, and use this for claims about what a " +
				"person would have seen. Needs no device. The default judge, Claude through the Anthropic " +
				"API, needs an Anthropic credential and each check is a paid call; it is built but not yet " +
				"measured against claims with known answers. Judges through \"openai:<name>\" are measured " +
				"(docs/guides/verifier.md). A live check is not built yet.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"claim": map[string]interface{}{
						"type":        "string",
						"description": "What should be true, precisely: \"the terms box was ticked after the tap\".",
					},
					"record": map[string]interface{}{
						"type":        "string",
						"description": "A recording: the .zip `app_trace` with action stop saved.",
					},
					"model": map[string]interface{}{
						"type":        "string",
						"description": "The model that judges. Defaults to claude-opus-5-5, not yet measured. \"openai:<name>\" asks a model through the OpenAI-compatible API: Ollama on this machine by default, with no credential; MOBIUM_AI_BASE_URL names another server, which the recording is then sent to, and MOBIUM_AI_API_KEY its key.",
					},
				},
				"required":             []string{"claim", "record"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_recording",
			Description: "Read a recording — the .zip app_trace saved — through the views a verifier uses: " +
				"summary (title, how many calls, which tools, which failed), calls (in order, a page at a " +
				"time), call (one in full: arguments, result or error, where it touched), screen (the " +
				"map's elements after a call, as text), screenshot (the image after a call) and search. " +
				"Read-only: nothing is extracted, run or fetched. With app_verdict it lets you be the " +
				"judge of a claim yourself, with no model credential on the machine: read, then give a " +
				"verdict that cites the calls it rests on. Needs no device.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"record": map[string]interface{}{"type": "string", "description": "The recording: the .zip `app_trace` with action stop saved."},
					"read": map[string]interface{}{"type": "string", "enum": []string{"summary", "calls", "call", "screen", "screenshot", "search"},
						"description": "Which view."},
					"id":     map[string]interface{}{"type": "string", "description": "A call's id (\"call@3\"), for call, screen and screenshot."},
					"offset": map[string]interface{}{"type": "integer", "description": "Where a page of calls or search hits starts, from 0."},
					"query":  map[string]interface{}{"type": "string", "description": "What to search for, any case, for search."},
					"path":   map[string]interface{}{"type": "string", "description": "Where to save a screenshot; without one it comes back inline."},
				},
				"required":             []string{"record", "read"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_verdict",
			Description: "Give a verdict on a claim about a recording, and have it held to the rules " +
				"app_check holds a model to: status passed, failed or inconclusive; a summary; at most " +
				"12 observations; and evidence for passed or failed that cites at least one call the " +
				"recording holds, by id (call@3). Inconclusive when the recording cannot settle the " +
				"claim — missing evidence is never success. Read the recording with app_recording " +
				"first. Answers the verdict as accepted, or why it was not. Needs no device and no credential.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"claim":   map[string]interface{}{"type": "string", "description": "The claim judged."},
					"record":  map[string]interface{}{"type": "string", "description": "The recording it was judged on."},
					"status":  map[string]interface{}{"type": "string", "enum": []string{"passed", "failed", "inconclusive"}},
					"summary": map[string]interface{}{"type": "string", "description": "The verdict in a sentence or two."},
					"evidence": map[string]interface{}{"type": "array", "maxItems": 12, "items": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"type":    map[string]interface{}{"type": "string", "enum": []string{"observation"}},
							"summary": map[string]interface{}{"type": "string", "description": "What was recorded, citing the call: \"call@3: the screen shows Accept terms checked\"."},
						},
						"required": []string{"type", "summary"}, "additionalProperties": false,
					}},
				},
				"required":             []string{"claim", "record", "status", "summary", "evidence"},
				"additionalProperties": false,
			},
		},
		{
			Name: "app_find",
			Description: "Find elements matching a locator and return their refs, without " +
				"tapping or scrolling. On Android a list holds only the rows in view, so no match " +
				"may mean further down: the answer says when a list scrolls, and app_scroll_to " +
				"looks there. Locator kinds: text, label, testid, role, class, path. Roles: " +
				strings.Join(roles, ", ") + ".",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": withDevice(map[string]interface{}{
					"locator": map[string]interface{}{
						"type":        "string",
						"description": "For example \"text=Sign In\", \"role=button\", \"testid=submit\".",
					},
				}),
				"required":             []string{"locator"},
				"additionalProperties": false,
			},
		},
	}
	for i := range tools {
		tools[i].Annotations = Annotations(tools[i].Name)
		tools[i].OutputSchema = OutputSchema(tools[i].Name)
	}
	return tools
}

// ToolNames lists every dispatchable tool, for error messages.
func ToolNames() []string {
	schemas := GetToolSchemas()
	names := make([]string, 0, len(schemas))
	for _, t := range schemas {
		names = append(names, t.Name)
	}
	return names
}

// PathArguments names each tool's arguments that are paths on the caller's
// machine. A relative one is the caller's to resolve — the daemon's working
// directory is wherever it happened to start — so the CLI and `pipe` make
// them absolute before a call leaves the caller's process. A tool that
// takes a new path argument belongs here.
var PathArguments = map[string][]string{
	"app_install":    {"path"},
	"app_clear_data": {"path"},
	"app_screenshot": {"path"},
	"app_location":   {"gpx"},
	"app_record":     {"path"},
	"app_audio":      {"path"},
	"app_trace":      {"path"},
	"app_check":      {"record"},
	"app_recording":  {"record", "path"},
	"app_verdict":    {"record"},
	"app_upload":     {"path"},
	"app_download":   {"path"},
	"app_source":     {"path"},
}

// AbsolutePaths makes each path argument of a call absolute, against this
// process's directory, the steps of an app_batch included. A front door that
// runs in its caller's directory calls it before the call: the CLI and
// `mobium pipe` for their caller, and `mobium mcp`, which its host starts in
// a directory the agent never sees — it saved a relative path where it was
// asked and answered with it unresolved, so the agent was told "out/x.wav"
// and not where that was. CHALLENGES 286. Never the daemon: its directory is
// wherever it started, which is nobody's.
func AbsolutePaths(tool string, args map[string]interface{}) {
	if tool == "app_batch" {
		steps, _ := args["steps"].([]interface{})
		for _, item := range steps {
			step, _ := item.(map[string]interface{})
			name, _ := step["name"].(string)
			stepArgs, _ := step["arguments"].(map[string]interface{})
			if name != "" && name != "app_batch" && stepArgs != nil {
				AbsolutePaths(name, stepArgs)
			}
		}
		return
	}
	for _, key := range PathArguments[tool] {
		if p, ok := args[key].(string); ok && p != "" && !filepath.IsAbs(p) {
			if abs, err := filepath.Abs(p); err == nil {
				args[key] = abs
			}
		}
	}
}
