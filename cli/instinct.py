#!/usr/bin/env python3
"""
Unofficial Instinct desktop client — Phase 1 CLI.

Reverse-engineered from the Instinct app (co.instinct.mobile). Talks directly to Instinct's
GraphQL API + SSE event stream, using YOUR OWN logged-in session. Third-party client; not
affiliated with Instinct.

AUTH (web-session cookie path — the consumer door):
  The device-code CLI login (startCliLogin/approveCliLogin) is STAFF-ONLY — a normal MEMBER
  account gets "employee access required". So instead we log in the way the website does
  (phone + SMS code, or passkey) and reuse the resulting session cookie:

      python cli/instinct.py login     # reads your Instinct cookie from Chrome (already signed in)
      python cli/instinct.py whoami     # verifies the session
      python cli/instinct.py chat       # chat (default command)
      python cli/instinct.py chat --raw # also print raw SSE lines (debug)

  The session is an httpOnly cookie on .instinct.com that the server refreshes as you use it,
  so one login lasts. Saved to secrets/session.json (gitignored). On a hard 401, run `login`
  again.

HOW IT TALKS:
  * SEND:    POST /-/api/graphql  sendPersistentChatMessage(input:{source:APP,message,...})
  * NOTIFY:  SSE at /client-events/ticket-stream (Bearer <ticket> from createClientEventsTicket)
             emits chat.changed / chat.run / chat.typing. chat.changed(reason=chat_event_created)
             carries a latestEventId but NOT the text.
  * PULL:    for each new 'app'-channel event, query chatHistoryEvent(chatId,eventId) -> message.

  api.instinct.com is behind Cloudflare -> curl_cffi (TLS impersonation). A plain requests/urllib
  call returns 403 (CF error 1010).
"""
import argparse, json, os, sys, threading, time, uuid

try:
    from curl_cffi import requests
except ImportError:
    sys.exit("Missing dep. Run:  pip install curl_cffi")

ORIGIN = "https://api.instinct.com"
API = ORIGIN + "/-/api"
WEB_ORIGIN = "https://app.instinct.com"
HERE = os.path.dirname(os.path.abspath(__file__))
SESSION_FILE = os.environ.get(
    "INSTINCT_SESSION", os.path.join(HERE, "..", "secrets", "session.json"))
IMPERSONATE = "chrome"

# Headers the website sends; mirroring them keeps Cloudflare + any CSRF/origin checks happy.
BASE_HEADERS = {
    "content-type": "application/json",
    "accept": "application/json",
    "origin": WEB_ORIGIN,
    "referer": WEB_ORIGIN + "/",
    "x-instinct-client": "web",
}

EVENT_QUERY = """
query useChatHistoryEventQuery($chatId: ID!, $eventId: ID!) {
  chatHistoryEvent(chatId: $chatId, eventId: $eventId, source: APP) {
    id type createdAt
    message { id role content clientMessageId origin { kind agentDisplayName } }
    error { message }
    toolInvocation { toolName }
  }
}
""".strip()


# --------------------------------------------------------------------------- session

def load_cookies():
    if not os.path.exists(SESSION_FILE):
        sys.exit("No session. Run:  python cli/instinct.py login")
    with open(SESSION_FILE) as f:
        return json.load(f).get("cookies", [])


def save_cookies(cookies):
    os.makedirs(os.path.dirname(SESSION_FILE), exist_ok=True)
    with open(SESSION_FILE, "w") as f:
        json.dump({"cookies": cookies, "savedAt": int(time.time())}, f, indent=2)
    try:
        os.chmod(SESSION_FILE, 0o600)
    except OSError:
        pass


def new_session(cookies):
    s = requests.Session()
    for c in cookies:
        try:
            s.cookies.set(c["name"], c["value"],
                          domain=c.get("domain", ".instinct.com"), path=c.get("path", "/"))
        except Exception:
            pass
    return s


_SESSION = None


def session():
    global _SESSION
    if _SESSION is None:
        _SESSION = new_session(load_cookies())
    return _SESSION


# --------------------------------------------------------------------------- graphql

def gql(query, variables=None):
    h = dict(BASE_HEADERS)
    h["x-request-id"] = str(uuid.uuid4())
    r = session().post(API + "/graphql",
                       json={"query": query, "variables": variables or {}},
                       headers=h, impersonate=IMPERSONATE, timeout=30)
    if r.status_code == 403:
        raise RuntimeError("HTTP 403 (Cloudflare). TLS impersonation may need updating.")
    if r.status_code != 200:
        raise RuntimeError(f"HTTP {r.status_code}: {r.text[:300]}")
    data = r.json()
    if data.get("errors"):
        msg = json.dumps(data["errors"])[:300]
        if "authentication required" in msg:
            raise RuntimeError("Session expired. Run:  python cli/instinct.py login")
        raise RuntimeError("GraphQL error: " + msg)
    return data["data"]


def get_or_create_chat():
    q = "mutation { getOrCreatePersistentChat(source: APP) { id title status } }"
    return gql(q)["getOrCreatePersistentChat"]


def create_ticket():
    q = "mutation { createClientEventsTicket { ticket expiresAt streamUrl } }"
    return gql(q)["createClientEventsTicket"]


def send_message(text, client_message_id):
    q = ("mutation ($input: SendPersistentChatMessageInput!) { "
         "sendPersistentChatMessage(input: $input) { chatId wakeId ingressEventId } }")
    v = {"input": {"source": "APP", "message": text, "draftEdits": [],
                   "clientMessageId": client_message_id}}
    return gql(q, v)["sendPersistentChatMessage"]


def fetch_event(chat_id, event_id):
    d = gql(EVENT_QUERY, {"chatId": chat_id, "eventId": event_id})
    return d.get("chatHistoryEvent")


# --------------------------------------------------------------------------- login

def _save_and_verify(cookies, how):
    global _SESSION
    if not cookies:
        sys.exit("No instinct.com cookies found. Sign in at app.instinct.com first, then re-run.")
    save_cookies(cookies)
    _SESSION = None  # force reload with the new cookies
    names = ", ".join(sorted({c["name"] for c in cookies}))
    try:
        u = gql("query { authSession { user { id name } } }")["authSession"]["user"]
    except Exception as e:
        print(f"Saved {len(cookies)} cookie(s) [{names}] from {how}, but verification failed:\n  {e}")
        return
    print(f"\n✓ Signed in as {u.get('name')} ({u.get('id')}).")
    print(f"  Captured {len(cookies)} cookie(s) [{names}] from {how} -> {os.path.relpath(SESSION_FILE)}")
    print("  Now run:  python cli/instinct.py chat")


def _chrome_profile_cookie_files(only=None):
    """All Chrome profile cookie DBs (Default, Profile 1, 2, …), newest path first."""
    import glob, platform
    home = os.path.expanduser("~")
    s = platform.system()
    if s == "Darwin":
        base = os.path.join(home, "Library", "Application Support", "Google", "Chrome")
    elif s == "Windows":
        base = os.path.join(os.environ.get("LOCALAPPDATA", ""), "Google", "Chrome", "User Data")
    else:
        base = os.path.join(home, ".config", "google-chrome")
    if only:
        names = [only]
    else:
        names = ["Default"] + [os.path.basename(p)
                               for p in sorted(glob.glob(os.path.join(base, "Profile *")))]
    files = []
    for n in names:
        for sub in (os.path.join("Network", "Cookies"), "Cookies"):
            f = os.path.join(base, n, sub)
            if os.path.isfile(f):
                files.append(f)
                break
    return files


def _profile_label(f):
    p = os.path.dirname(f)
    if os.path.basename(p) == "Network":
        p = os.path.dirname(p)
    return os.path.basename(p)


def cmd_login(args):
    if args.paste:
        print("Paste your instinct.com Cookie header, then press Enter")
        print("(Chrome DevTools > Application > Cookies, or copy the request 'Cookie:' header):")
        raw = sys.stdin.readline().strip()
        if raw.lower().startswith("cookie:"):
            raw = raw.split(":", 1)[1].strip()
        cookies = []
        for part in raw.split(";"):
            if "=" in part:
                k, v = part.strip().split("=", 1)
                cookies.append({"name": k.strip(), "value": v.strip(),
                                "domain": ".instinct.com", "path": "/"})
        _save_and_verify(cookies, "manual paste")
        return

    try:
        import browser_cookie3
    except ImportError:
        sys.exit("Need browser_cookie3:  pip install browser_cookie3\n"
                 "(or:  python cli/instinct.py login --paste)")

    def inst(cj):
        return [c for c in cj if (c.domain or "").lstrip(".").endswith("instinct.com")]

    chosen, cs = None, []
    if args.browser == "chrome":
        files = [args.cookie_file] if args.cookie_file else _chrome_profile_cookie_files(args.profile)
        if not files:
            sys.exit("No Chrome profiles found. Use --browser <name>, or:  login --paste")
        for f in files:
            try:
                got = inst(browser_cookie3.chrome(cookie_file=f, domain_name="instinct.com"))
            except Exception:
                continue
            if got:
                chosen, cs = f, got
                if any(c.name == "__Host-instinct_session" for c in got):
                    break  # the session cookie — this is the profile we want
    else:
        loader = getattr(browser_cookie3, args.browser, None)
        if loader is None:
            sys.exit(f"Unknown browser '{args.browser}'. Try: chrome, brave, edge, firefox, safari.")
        try:
            cs, chosen = inst(loader(domain_name="instinct.com")), args.browser
        except Exception as e:
            sys.exit(f"Couldn't read {args.browser} cookies: {e}\n  Fallback:  login --paste")

    if not cs:
        sys.exit("No instinct.com cookies found in any Chrome profile.\n"
                 "Sign in at app.instinct.com, or use:  login --paste")
    cookies = [{"name": c.name, "value": c.value,
                "domain": c.domain or "api.instinct.com", "path": c.path or "/"} for c in cs]
    how = f"chrome · {_profile_label(chosen)}" if chosen and os.sep in str(chosen) else str(chosen)
    _save_and_verify(cookies, how)


def cmd_whoami(args):
    u = gql("query { authSession { user { id name email roles } } }")["authSession"]["user"]
    roles = ",".join(u.get("roles") or [])
    print(f"● {u.get('name')}  <{u.get('email')}>  id={u['id']}  roles={roles}")


# --------------------------------------------------------------------------- chat

def render_event(ev, my_msg_ids):
    if not ev:
        return False
    msg = ev.get("message")
    if msg:
        cmid = msg.get("clientMessageId")
        if cmid and cmid in my_msg_ids:
            return False
        role = (msg.get("role") or "").lower()
        content = msg.get("content") or ""
        who = (msg.get("origin") or {}).get("agentDisplayName") or "instinct"
        if role in ("user", "human"):
            return False
        if content.strip():
            print(f"\n{who}: {content}\n› ", end="", flush=True)
            return True
    tool = ev.get("toolInvocation")
    if tool and tool.get("toolName"):
        print(f"\n  … using {tool['toolName']}", flush=True)
    err = ev.get("error")
    if err and err.get("message"):
        print(f"\n  [error] {err['message']}", flush=True)
    return False


def stream_events(chat_id, my_msg_ids, stop, raw):
    seen = set()
    while not stop.is_set():
        try:
            t = create_ticket()
        except Exception as e:
            print("[ticket error:", e, "]")
            time.sleep(3)
            continue
        url = ORIGIN + t["streamUrl"]
        h = {"accept": "text/event-stream",
             "authorization": "Bearer " + t["ticket"],
             "user-agent": "Instinct/0.6.8"}
        try:
            r = session().get(url, headers=h, impersonate=IMPERSONATE, stream=True, timeout=600)
            for raw_line in r.iter_lines():
                if stop.is_set():
                    break
                if not raw_line:
                    continue
                line = raw_line.decode("utf-8", "replace")
                if raw:
                    print("  ⟵ " + line)
                if not line.startswith("data:"):
                    continue
                try:
                    ev = json.loads(line[5:].strip())
                except Exception:
                    continue
                if ev.get("type") == "chat.changed" and ev.get("reason") == "chat_event_created" \
                        and ev.get("channel") == "app":
                    eid = ev.get("latestEventId")
                    if eid and eid not in seen:
                        seen.add(eid)
                        try:
                            render_event(fetch_event(chat_id, eid), my_msg_ids)
                        except Exception as e:
                            print("[fetch error:", e, "]")
        except Exception as e:
            if stop.is_set():
                break
            print("[stream reconnect:", e, "]")
            time.sleep(2)


def cmd_chat(args):
    chat = get_or_create_chat()
    print(f"● connected · chat {chat['id']} ({chat.get('title')}) · status {chat.get('status')}")
    my_msg_ids = set()
    stop = threading.Event()
    th = threading.Thread(target=stream_events,
                          args=(chat["id"], my_msg_ids, stop, args.raw), daemon=True)
    th.start()
    print("type a message (Ctrl-C to quit):")
    try:
        while True:
            text = input("› ").strip()
            if not text:
                continue
            cmid = uuid.uuid4().hex
            my_msg_ids.add(cmid)
            send_message(text, cmid)
    except (KeyboardInterrupt, EOFError):
        stop.set()
        print("\nbye")


# --------------------------------------------------------------------------- cli

def main():
    ap = argparse.ArgumentParser(prog="instinct", description="Unofficial Instinct CLI client")
    ap.add_argument("--raw", action="store_true", help="print raw SSE lines (chat)")
    sub = ap.add_subparsers(dest="cmd")
    pl = sub.add_parser("login", help="capture your Instinct web-session cookie")
    pl.add_argument("--browser", default="chrome",
                    help="browser to read cookies from (default: chrome; auto-scans its profiles)")
    pl.add_argument("--profile", default=None,
                    help="limit to one Chrome profile, e.g. 'Profile 2'")
    pl.add_argument("--cookie-file", dest="cookie_file", default=None,
                    help="read cookies from a specific Chrome Cookies DB path")
    pl.add_argument("--paste", action="store_true",
                    help="paste the cookie manually instead of reading a browser")
    sub.add_parser("whoami", help="show the signed-in account")
    pc = sub.add_parser("chat", help="chat (default)")
    pc.add_argument("--raw", action="store_true", help="print raw SSE lines")
    args = ap.parse_args()

    if args.cmd == "login":
        cmd_login(args)
    elif args.cmd == "whoami":
        cmd_whoami(args)
    else:  # default -> chat (supports bare `instinct` and `instinct --raw`)
        cmd_chat(args)


if __name__ == "__main__":
    main()
