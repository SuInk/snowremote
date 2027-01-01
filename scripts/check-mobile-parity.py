"""Flag new iOS mobilecore calls and events without an Android counterpart."""
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[1]


def source(directory, pattern):
    files = sorted((ROOT / directory).rglob(pattern))
    if not files:
        sys.exit(f"No sources found under {directory}")
    text = "\n".join(p.read_text() for p in files if not p.name.endswith("_test.go"))
    return re.sub(r"(?m)^\s*//.*", "", text)


# Swift and Kotlin use different native identity providers. Check the equivalent
# operations on Android instead of ignoring these features.
EQUIVALENTS = {
    "AccountAppleLink": {"AccountAppleLinkFinish"},
    "AccountAppleNonce": {"AccountAppleBegin", "AccountAppleFinish"},
    "AccountAppleSignIn": {"AccountAppleFinish"},
    "AccountGoogleBegin": {"AccountGoogleNonce"},
    "AccountGoogleFinish": {"AccountGoogleSignIn"},
    "AccountGoogleLinkFinish": {"AccountGoogleLink"},
    # Android pins the microphone permission result to the selected host.
    "StartMicrophone": {"StartHostMicrophone"},
}


def calls(text, exports):
    tokens = re.findall(r"(?:\.|\bMobilecore)([A-Za-z]\w*)\s*\(", text)
    return {exports[t.lower()] for t in tokens if t.lower() in exports}


def main():
    go = source("mobilecore", "*.go")
    swift = source("ios/AnyRemote", "*.swift")
    # Swift imports gomobile's SignIn methods with an "in" argument label.
    swift = swift.replace("Sign(in:", "SignIn(")
    # Swift moves the WithKey suffix of SaveSSHHostWithKey into the first label.
    swift = swift.replace("saveSSHHost(withKey:", "saveSSHHostWithKey(")
    kotlin = source("android/app/src/main", "*.kt")
    methods = re.findall(r"^func (?:\(\w+ \*Core\) )?([A-Z]\w*)\(", go, re.M)
    exports = {name.lower(): name for name in methods}
    ios, android = calls(swift, exports), calls(kotlin, exports)
    missing = set()
    for name in ios:
        missing.update(EQUIVALENTS.get(name, {name}) - android)
    events = set(re.findall(r"\bMobilecore((?:Event|ErrCode|ErrDetail)\w+)", swift))
    missing.update(events - set(re.findall(r"\bMobilecore\.((?:Event|ErrCode|ErrDetail)\w+)", kotlin)))
    if not ios or not events:
        sys.exit("Cannot read iOS mobilecore usage")
    print(f"Checked {len(ios)} iOS mobilecore calls and {len(events)} events/error codes.")
    if missing:
        sys.exit("Missing Android counterparts: " + ", ".join(sorted(missing)))


if __name__ == "__main__":
    main()
