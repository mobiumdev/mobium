using System.Collections.Generic;

namespace Mobium
{
    /// <summary>One actionable thing on screen.</summary>
    public sealed class Element
    {
        /// <summary>The <c>@e1</c> handle, valid only for the screen it came from. Empty for a match the map filters out.</summary>
        public string Ref { get; }

        /// <summary>What a person would call it.</summary>
        public string Label { get; }

        /// <summary>button, input, list and so on; empty if Mobium could not say.</summary>
        public string Role { get; }

        /// <summary>How the ref resolves on a later screen, as <c>kind=value</c>.</summary>
        public string Locator { get; }

        /// <summary>Where it is, in device pixels.</summary>
        public Bounds Bounds { get; }

        /// <summary>The WebView it came from; empty for native elements.</summary>
        public string Context { get; }

        /// <summary>A checkbox, radio or switch's state; null for anything with no such state.</summary>
        public bool? Checked { get; }

        /// <summary>True for what the platform reports chosen: the current tab, a segment.</summary>
        public bool Selected { get; }

        /// <summary>What a slider reads, as the app states it ("80%", "1.2"); empty for anything else.</summary>
        public string Value { get; }

        /// <summary>True for what the platform reports not enabled: an action on it waits, then is refused.</summary>
        public bool Disabled { get; }

        /// <summary>True for what the platform reports holding input focus: the field typed into, a TV's tile.</summary>
        public bool Focused { get; }

        /// <summary>Builds an element record.</summary>
        public Element(string @ref, string label, string role, string locator, Bounds bounds, string context,
            bool? @checked = null, bool selected = false, string value = "", bool disabled = false, bool focused = false)
        {
            Ref = @ref; Label = label; Role = role;
            Locator = locator; Bounds = bounds; Context = context; Checked = @checked; Selected = selected;
            Value = value; Disabled = disabled; Focused = focused;
        }

        internal static Element From(IDictionary<string, object?> m)
        {
            var loc = Json.AsObject(m.TryGetValue("locator", out var l) ? l : null);
            var whole = loc.Count == 0 ? "" : Json.Str(loc, "string");
            var locator = whole != "" ? whole
                : loc.Count == 0 ? "" : Json.Str(loc, "kind") + "=" + Json.Str(loc, "value");
            return new Element(
                Json.Str(m, "ref"),
                Json.Str(m, "label"),
                Json.Str(m, "role"),
                locator,
                Bounds.From(Json.AsObject(m.TryGetValue("bounds", out var b) ? b : null)),
                Json.Str(m, "context"),
                m.TryGetValue("checked", out var c) && c is bool isChecked ? isChecked : (bool?)null,
                m.TryGetValue("selected", out var s) && s is bool isSelected && isSelected,
                Json.Str(m, "value"),
                m.TryGetValue("disabled", out var d) && d is bool isDisabled && isDisabled,
                m.TryGetValue("focused", out var f) && f is bool isFocused && isFocused);
        }

        /// <summary>The ref and label, with the role in brackets when there is one.</summary>
        public override string ToString()
        {
            var name = (Ref + " " + Label).Trim();
            return string.IsNullOrEmpty(Role) ? name : name + " (" + Role + ")";
        }
    }
}
