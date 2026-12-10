# Links, and the apps an agent may use

A deep link is the quickest way to a screen: `mobiumshop://cart` instead of
four taps. It is also the one call whose app nobody names. The device decides
which app a link opens in. Under an app list (`--apps`), that is a way out of
the list, and on a real phone `tel:` and `sms:` call and text real people.

This guide covers what Mobium does with a link, the four controls a tester
sets, and why each exists. Every command and line of output below ran on
2026-12-09, against [Morpho Market](https://github.com/mobiumdev/morpho-market)
on an Android 15 emulator and an iOS 26.5 simulator. The same controls ran on
a Pixel 8 Pro on Android 17 and an iPhone on iOS 27.2.1:
[§5, on real phones](#on-real-phones).

## Contents

- [1. Why a link needs a rule](#1-why-a-link-needs-a-rule)
- [2. The four controls](#2-the-four-controls)
- [3. How a link is decided](#3-how-a-link-is-decided)
- [4. Setting them](#4-setting-them)
- [5. Each platform](#5-each-platform)
- [6. What giving a link to an app does not test](#6-what-giving-a-link-to-an-app-does-not-test)
- [7. Recipes](#7-recipes)

## 1. Why a link needs a rule

`--apps dev.mobium.shop` holds an agent to one app. A tap with another app in
front is refused, and so is a call that names another app. A link names no
app, so without a rule it would be a way out:

- `https://shop.example.com/cart` opens in Chrome when no app claims the
  domain, and in the shop app when one does and Android approved it.
- `mobiumshop://cart` opens in whichever installed app declares the scheme.
  Two apps may declare it.
- `tel:5550100` opens the phone app, and on a real phone it dials.

So Mobium must know where a link goes before it opens it. Asking afterwards
is too late: the other app is already open.

## 2. The four controls

| Control | Set by | What it does |
| --- | --- | --- |
| App list | `--apps`, `MOBIUM_APPS` | The only apps a call may name or act on. A link with no app named opens only where the device says, in advance, that an allowed app takes it. |
| `app` on the call | the caller: `app_open_url` `app`, `mobium open --app` | Gives this link to this app and no other. Under an app list, the app must be on it. |
| Allow list | `--allow-link`, `MOBIUM_ALLOW_LINKS` | `pattern=app` rules. A link that matches is given to that app, as if the call had named it. Under an app list, the app must be on it. |
| Deny list | `--deny-link`, `MOBIUM_DENY_LINKS` | Patterns that are always refused, with or without an app list, and even with `app` named. |

The app list, the allow list and the deny list are set where Mobium starts,
never by a call. An agent can name an app, but only one the lists allow. It
cannot lift a list.

A pattern is a whole link in which `*` stands for any run of characters,
compared without case. `mobiumshop://*` matches every link of that scheme.
`https://shop.example.com/app/*` matches one path on one host, and not
`https://evil.example/?https://shop.example.com/app/`. A rule's app comes
after its last `=`, since a link's query may hold one and an app id never
does: `mobiumshop://bugs?on=*=dev.mobium.shop` gives `bugs?on=` links to
`dev.mobium.shop`.

The deny list is empty unless you set it. On a real phone you SHOULD set at
least `tel:* sms:* facetime:* facetime-audio:* mailto:*`.

## 3. How a link is decided

`app_open_url` checks in this order, and the first that decides, decides:

1. **The deny list.** A link that matches is refused, whatever else is set.
2. **`app`, when the call names one.** Under an app list it must be on the
   list. The link goes to that app and no other.
3. **The allow list.** The first rule that matches gives the link to its app,
   which an app list must allow.
4. **The app list.** With no app chosen, the device is asked where the link
   goes. A link to an allowed app opens. One the device sends to another app,
   to no app or to a chooser is refused. So is one it cannot tell in advance.
5. **No list.** The link opens wherever the device sends it.

A link given to an app, by `app` or by a rule, is confirmed by that app
coming to the front. If another app is in front after it, the call fails
with `not_confirmed`. Whether the app acted on the link is on its screen: no
platform reports it.

## 4. Setting them

For an agent over MCP, as flags. Each `--allow-link` and `--deny-link` takes
one entry and may be repeated:

```sh
claude mcp add mobium -- mobium mcp --device emulator-5554 \
  --apps dev.mobium.shop \
  --allow-link 'mobiumshop://*=dev.mobium.shop' \
  --deny-link 'tel:*' --deny-link 'sms:*'
```

Three calls the agent made, as the protocol carried them:

```
{"url": "mobiumshop://bugs?off=all"} -> ok | gave mobiumshop://bugs?off=all to dev.mobium.shop (link rule mobiumshop://*=dev.mobium.shop)
{"url": "tel:5550100"} -> isError | tel:5550100 is on this Mobium's deny list (tel:*) / next: only whoever starts Mobium can change the deny list (MOBIUM_DENY_LINKS, or mobium mcp --deny-link)
{"url": "https://example.com", "app": "com.android.chrome"} -> isError | app_open_url names com.android.chrome, and this Mobium may act only on dev.mobium.shop / next: give the link to one of the allowed apps with app
```

For the command line and the five language clients, as environment
variables, entries separated by spaces. The clients start `mobium pipe`,
which reads the same variables, so a test sets them where it runs:

```sh
export MOBIUM_APPS=dev.mobium.shop
export MOBIUM_ALLOW_LINKS='mobiumshop://*=dev.mobium.shop https://shop.example.com/*=dev.mobium.shop'
export MOBIUM_DENY_LINKS='tel:* sms:*'
```

**Adding a link to the allow list** is adding an entry. **Taking one off the
deny list** is removing its entry. Both take effect from the next call on the
command line, and from the next start of `mobium mcp`. Agents never change
them, which is the point: an agent that could widen its own lists would not
be limited by them.

A rule that cannot work is refused where Mobium starts, not at the first link:

```
$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='https://*=com.apple.mobilesafari' mobium current
error: the link rule https://*=com.apple.mobilesafari gives links to com.apple.mobilesafari, which the app list (dev.mobium.shop) does not allow

$ MOBIUM_ALLOW_LINKS='mobiumshop://*' mobium current
error: "mobiumshop://*" is not a link rule: write pattern=app, e.g. "mobiumshop://*=dev.mobium.shop"
```

Every list a command's environment sets travels with each call. A daemon
another command started without the lists still applies them, and lists from
several places add up: an app must pass every app list, and a link matching
any deny list is refused.

## 5. Each platform

### Android

Android can say where a link goes before it opens, so an app list alone
handles most links:

```
$ MOBIUM_APPS=dev.mobium.shop mobium --device emulator-5554 open 'mobiumshop://bugs?off=all'
opened mobiumshop://bugs?off=all

$ MOBIUM_APPS=dev.mobium.shop mobium --device emulator-5554 open 'https://shop.example.com/cart'
error: https://shop.example.com/cart would open in com.android.chrome, and this Mobium may act only on dev.mobium.shop
next: give the link to an allowed app with app, or open a link an allowed app handles
```

The answer names an app only when a different one came forward: here the
store was already in front. An approved App Link is resolved the same way,
so it opens in its app under an app list with no rule (CHALLENGES 494).

A link given to an app goes as `am start -p <package>`. Android then delivers
it only if the app declares it, and refuses it otherwise:

```
$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='https://shop.example.com/*=dev.mobium.shop' mobium --device emulator-5554 open 'https://shop.example.com/cart'
error: dev.mobium.shop does not open https://shop.example.com/cart: it declares no activity for that link
next: the link rule https://shop.example.com/*=dev.mobium.shop sends it there; only whoever starts Mobium can change the rule (MOBIUM_ALLOW_LINKS, or mobium mcp --allow-link)
```

An app that claims the link gets the same intent from `-p` as from a plain
open of an approved App Link: the same data, categories, flags and referrer,
whether Android approved the domain or not. That was measured with a probe app
on an Android 15 emulator and on an Android 17 phone.

### iOS

iOS itself says which app took a link only after it opened. On a
simulator, Mobium reads the schemes the installed apps declare, so a custom
scheme that one allowed app declares opens under an app list
(CHALLENGES 493). A web link is refused, since the simulator's approvals are
not read:

```
$ MOBIUM_APPS=dev.mobium.shop mobium --driver wda --device <sim> open 'mobiumshop://bugs?off=all'
opened mobiumshop://bugs?off=all in dev.mobium.shop

$ MOBIUM_APPS=dev.mobium.shop mobium --driver wda --device <sim> open 'https://shop.example.com/cart'
error: app_open_url cannot tell which app https://shop.example.com/cart would open in before it opens, and this Mobium may act only on dev.mobium.shop
next: give the link to an allowed app with app, which opens it there and nowhere else
```

A real iPhone's apps are not on the Mac, so there every link with no app
chosen is refused, the store's own scheme included ([on real
phones](#on-real-phones)).

An allow rule, or `app`, opens any of them. The link goes through XCTest's
open-with-application, on a simulator and on an iPhone alike:

```
$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='mobiumshop://*=dev.mobium.shop' mobium --driver wda --device <sim> open 'mobiumshop://bugs?off=all'
gave mobiumshop://bugs?off=all to dev.mobium.shop (link rule mobiumshop://*=dev.mobium.shop)
```

The app gets any link given to it, a web link included, whether or not it
claims it:

```
$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='https://shop.example.com/*=dev.mobium.shop' mobium --driver wda --device <sim> open 'https://shop.example.com/cart'
gave https://shop.example.com/cart to dev.mobium.shop as a URL, not as a universal link (link rule https://shop.example.com/*=dev.mobium.shop)
```

The deny list holds on both:

```
$ MOBIUM_DENY_LINKS='tel:* sms:*' mobium --driver wda --device <sim> open 'tel:5550100'
error: tel:5550100 is on this Mobium's deny list (tel:*)
next: only whoever starts Mobium can change the deny list (MOBIUM_DENY_LINKS, or mobium mcp --deny-link)
```

### On real phones

The same seven cases ran on a Pixel 8 Pro on Android 17 and an iPhone on
iOS 27.2.1, with Morpho Market the only app allowed:

| Case | Pixel | iPhone |
| --- | --- | --- |
| `--apps` only, `mobiumshop://bugs?off=all` | opened: Android named the shop in advance | refused: a real iPhone cannot tell in advance |
| a rule `mobiumshop://*=dev.mobium.shop` | given to the shop | given to the shop |
| a rule giving `https://shop.example.com/*` to the shop | refused: the shop declares no such link | given to the shop as a URL |
| deny `tel:*`, then `tel:5550100` | refused | refused |
| the same, naming the phone app with `--app` | refused | refused |
| a rule giving links to the browser, which `--apps` does not allow | refused at start | refused at start |
| the lists through `mobium mcp` | rule followed, `sms:` and `tel:` refused | rule followed, `sms:` and `tel:` refused |

After every case the shop was the app in front. No browser, phone or
messages app came forward, and nothing was dialed or sent: a denied link is
refused before anything reaches the device.

On the iPhone:

```
$ MOBIUM_APPS=dev.mobium.shop mobium --driver wda --device <iphone> open 'mobiumshop://bugs?off=all'
error: app_open_url cannot tell which app mobiumshop://bugs?off=all would open in before it opens, and this Mobium may act only on dev.mobium.shop
next: give the link to an allowed app with app, which opens it there and nowhere else

$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='mobiumshop://*=dev.mobium.shop' mobium --driver wda --device <iphone> open 'mobiumshop://bugs?off=all'
gave mobiumshop://bugs?off=all to dev.mobium.shop (link rule mobiumshop://*=dev.mobium.shop)

$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='https://shop.example.com/*=dev.mobium.shop' mobium --driver wda --device <iphone> open 'https://shop.example.com/cart'
gave https://shop.example.com/cart to dev.mobium.shop as a URL, not as a universal link (link rule https://shop.example.com/*=dev.mobium.shop)

$ MOBIUM_DENY_LINKS='tel:*' mobium --driver wda --device <iphone> open 'tel:5550100' --app com.apple.mobilephone
error: tel:5550100 is on this Mobium's deny list (tel:*)
next: only whoever starts Mobium can change the deny list (MOBIUM_DENY_LINKS, or mobium mcp --deny-link)
```

On the Pixel:

```
$ MOBIUM_APPS=dev.mobium.shop mobium --device <pixel> open 'mobiumshop://bugs?off=all'
opened mobiumshop://bugs?off=all

$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='mobiumshop://*=dev.mobium.shop' mobium --device <pixel> open 'mobiumshop://bugs?off=all'
gave mobiumshop://bugs?off=all to dev.mobium.shop (link rule mobiumshop://*=dev.mobium.shop)

$ MOBIUM_APPS=dev.mobium.shop MOBIUM_ALLOW_LINKS='https://shop.example.com/*=dev.mobium.shop' mobium --device <pixel> open 'https://shop.example.com/cart'
error: dev.mobium.shop does not open https://shop.example.com/cart: it declares no activity for that link
next: the link rule https://shop.example.com/*=dev.mobium.shop sends it there; only whoever starts Mobium can change the rule (MOBIUM_ALLOW_LINKS, or mobium mcp --allow-link)
```

Through `mobium mcp`, on either phone:

```
{"url": "mobiumshop://bugs?off=all"} -> ok | gave mobiumshop://bugs?off=all to dev.mobium.shop (link rule mobiumshop://*=dev.mobium.shop)
{"url": "sms:5550100"} -> isError | sms:5550100 is on this Mobium's deny list (sms:*) / next: only whoever starts Mobium can change the deny list (MOBIUM_DENY_LINKS, or mobium mcp --deny-link)
{"url": "tel:5550100", "app": "dev.mobium.shop"} -> isError | tel:5550100 is on this Mobium's deny list (tel:*) / next: only whoever starts Mobium can change the deny list (MOBIUM_DENY_LINKS, or mobium mcp --deny-link)
```

The Pixel's first link says "opened" without "in": the shop was already in
front, so no other app came forward to name.

## 6. What giving a link to an app does not test

A link given to an app tests what the app does with the link. It does not
test how the link reaches the app:

- **iOS universal links.** Opened by iOS, a claimed web link reaches a UIKit
  app as an `NSUserActivity` (`scene(_:continue:)`). Given to the app, it
  arrives as a URL (`scene(_:openURLContexts:)`), even for a path the app does
  not claim. An app that takes web links only as an activity ignores it. A
  SwiftUI app cannot tell the two apart: `onOpenURL` receives both. Measured
  on an iOS 26.5 simulator with a probe app whose claim the simulator fetched.
- **Routing.** Whether a tap on the link in a browser, a mail or a message
  lands in your app depends on the app's claim and the platform's approval.
  Neither `app` nor a rule asks.

To test those, open the link with no app chosen and no app list, then check
the app in front with `mobium current`.

## 7. Recipes

**An agent sets up a test through the app's links, on any device:**

```sh
mobium mcp --apps dev.mobium.shop --allow-link 'mobiumshop://*=dev.mobium.shop'
```

**An agent on a real phone, which must never call, text or mail:**

```sh
mobium mcp --device <phone> --apps dev.mobium.shop \
  --allow-link 'mobiumshop://*=dev.mobium.shop' \
  --deny-link 'tel:*' --deny-link 'sms:*' --deny-link 'facetime:*' \
  --deny-link 'facetime-audio:*' --deny-link 'mailto:*'
```

**A web link the app claims, kept in the app on Android and iOS alike:**

```sh
export MOBIUM_ALLOW_LINKS='https://shop.example.com/app/*=dev.mobium.shop'
```

**One call that must reach one app, with no rule:**

```sh
mobium open 'mobiumshop://cart' --app dev.mobium.shop
```
