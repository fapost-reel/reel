---
id: convention-daemon-and-page
type: convention
status: active
domains: []
paths:
  - "adapters/delivery/**"
  - "cmd/reel/**"
  - "cmd/reel-demo/**"
  - "adapters/builds/**"
summary: What the door, the live messages and a page may, must and must not do; how to add a screen and how the page is built.
reviewed_at: 2027-01-02
---
# What the daemon, the live messages and a page promise

## Practice

**The door** (`adapters/delivery/daemon`)

- MAY refuse more than the rule asks.
- MUST stand in front of every address, files and WebSockets included, compare the origin with its port, and refuse
  before the application sees the request.
- MUST NOT put the token or a code in a log, a program's arguments or a body it answers a browser with, listen on anything but the
  loopback addresses, or have an exception other than the swap of a one-time code for the cookie.

**The socket between two lines** (`adapters/delivery/daemon`, `cmd/reel`)

- MUST answer `/about` with the line, the build, its version, its release number where it is one, the page's address, the ports of the page and of Reverb, and the folders of
  the projects. Who asks takes no answer, another line's name or an older daemon that does not know the question for silence:
  next then takes no project, and stable adds one as with no next. The checks of stable run closed while a next that runs does not
  say its ports.
- `/back` is "reel back", the press "Go back": a Reel with a parent MUST know it, refuse while it starts or something is under way, and say why.
- `/stop` is no question of the other line but the follower's: only a next that runs under `make follow` MUST know it, and it MUST end only with
  nothing under way, the gate shut before the look (adr-20261230-a-follower-keeps-next-on-main).
- MUST NOT write anything into the other line's folder, or make it: it only dials the socket and reads its builds.

**A build under a parent** (`cmd/reel`, convention-core-ports)

- MUST answer every request with "Reel is starting" until its parent says "work".
- How the builds stand is asked for on every page (`GET /reel`), since a switch writes no event; a Reel that was started by itself
  is asked nothing. A press that is refused answers with the reason and changes nothing.
- The token of the page (the contract calls it `key`) is the parent's: made once as the parent starts, kept in its memory, and given to each build over the pipe alone, so an open tab
  stays signed in through a switch and through a build that did not start. A trial MUST NOT get it. A new parent signs every tab out.
- Only the first build opens the page itself. After a switch the parent MUST open it where the tabs were lost, which is where the build before or this one is
  older than version 2 of the contract or the port is chosen by the system, and MUST NOT where they stay or the person gave `--no-open`. On a failure it writes only that it
  failed, never the link. It opens none at a start at login or after a crash.
- While a build waits for "work" a page that is signed in gets 503: it MUST take that for a Reel that does not answer, and load nothing anew.

**The live messages** (`adapters/delivery/laravel/live`)

- MAY join several events into one message, and send one twice.
- MUST send each message to the project's channel and to `projects`, which the page of all projects listens to: a project added after that page was opened is
  heard there too.
- MUST tell of every run that has new events, and go on after a failure without passing over what was not sent.
- MUST NOT carry contents of artifacts, texts of events or amounts, or change data.

**The socket of an agent's tools** (`adapters/delivery/daemon`, `adapters/delivery/tools`,
adr-20261226-an-agent-acts-through-reels-tools-on-a-socket-of-its-own)

- MUST serve the tools alone, and no route that gives a link, a code or a cookie of the page.
- A conversation about a project gets a socket of its own (`cmd/reel/sockets.go`), never `tools.sock` or `reel.sock`: it MUST set
  the headers itself, dropping what the request carries, MUST pin reading to its project, and MUST be shut before anything else when
  the conversation closes (adr-20261226-a-project-conversation-acts-through-a-socket-of-its-own).
- MUST act through `adapters/delivery/acts`, on the one instance the page's handlers have, so that a tool is refused what a
  button is.
- MUST carry out what an action began though the client has gone.

**A terminal** (`adapters/delivery/laravel/terminal`, adr-20261224-one-terminal-is-one-socket-and-one-agent)

- MUST start an agent only for a ticket that was never used, and stop it with its socket, however that ends; the daemon's stop
  waits for the cleaning. A conversation about a project is the exception: the daemon holds it (`terminal.live`) and a socket
  attaches to it by a ticket of its own; it MUST end only on a press, a no to the project, the agent's exit, 4 hours, an hour with no page or the
  daemon's stop, and the daemon's stop waits for it too (adr-20261226-a-project-conversation-lives-in-the-daemon).
- MUST read the socket all the time, so that a page that goes is seen while a copy is made or the agent hangs.
- MUST NOT take from the page anything but typed bytes and a size, or let two sockets reach one agent at once: a second page
  that attaches to a conversation about a project takes it over, and the first is told.
- A pasted or dropped image is the one other thing, and never on the socket: `POST /terminal/{name}/paste` behind the door and the
  token of the form, for a terminal open in that page or a live conversation about a project by its name, its body limited before it is read (`executors.PasteLimit`, 10 MiB). The runtime
  takes png, jpeg, gif and webp by their content into the conversation's own state directory, and the page pastes the path. The
  sandbox's pasteboard and temporary folders stay closed.
- On the page the output is drawn as text: links (OSC 8) and the clipboard (OSC 52) are swallowed, the title is not taken.
- That holds in the short view too, where the CLI asks for the mouse and copies by OSC 52 itself. The page MUST NOT let such a write
  through, not even right after the person let go of the mouse: the CLI hands on an OSC 52 that stands in the output of a command
  whenever it draws it, so the first write could be the agent's. The page keeps the mouse, xterm selects, the wheel alone goes to the
  CLI, and a selection goes once other words stand under it. In the detailed view none of this is there.
- The view is the choice of the browser (`view.ts`), sent with the request for a ticket; the answer says the one the conversation has,
  and the page MUST go by that, for a live one may have been started with the other.

**A page** (`adapters/delivery/laravel/handlers`, `resources/js`)

- MUST read all its data and its cursor in one `Store.Read`: an event is either in the data or after the cursor. What comes from files,
  such as Jig's queue, is read after it: a change in between is then on the page already, or told to it. Jig writes no event, so such a
  page reads the files again when its window gets the focus.
- MUST ask in the background through `reload` of `socket.ts`, which loads the page anew when another build answers: the library leaves such an
  answer without a word. A page MUST load itself anew by `loadAnew` of `typed.ts`, which waits for what a person is typing; only a press
  of theirs loads it at once.
- MUST ask again from its cursor whenever a subscription takes effect, and never show old data as fresh.
- That reads more than one project MUST set `pause` in `live.ts`: every message of every project reaches it.
- MUST send props of its own types, not records of `domain/`.
- MUST show the text of artifacts and events only by interpolation, never as markup.
- MUST name the forge and its pull request with the words of `resources/js/forge.ts`, never with a word of its own or a condition on the
  service. They are the prop `forge`, read from `origin` on a full visit only, for 2 s at most: a live refresh starts neither git nor
  `glab`. For an `origin` that cannot be read the page says "origin". The list of programs on "This Mac" and the banner of the knowledge and
  specs pages for an `origin` of no forge Reel knows alone name GitHub and GitLab themselves: the list is of the whole Mac, where a
  project of each may stand, and the banner says which two Reel works with.
- MUST ask what takes a sandbox or the network after the page is shown, with `inertia.Defer` or a request of its own. The list of programs
  on "This Mac" says whether an account is signed in, never which one or on what server.
- MUST NOT load anything from the internet, or read a `.env` or the process environment: the application's environment
  is stated in `bootstrap`.

**An action** (`handlers/runs/act.go`, `start.go`)

- MUST name the stop it answers, or the commit when the question is about a merge, or the end of the wait for "Check again", be refused when the run has moved on, and show the refusal in place.
- MUST be sent once, however often it is pressed.
- MUST get what it needs of the machine through an interface that `cmd/reel` fills.
- MUST take its check and its lock from `adapters/delivery/acts`, where an agent's tool takes them too. Sending a message to the team takes no lock: a service outside may
  take its time, and the records let one press through.
- That waits for the person (`handlers/projects/folder.go`) MUST lift the framework's limit of 30 s on its route and bring one
  of its own, below the 5 minutes after which a browser gives up; MUST end with the request and with the daemon; and its page
  MUST end the request on `pagehide` too, since a browser keeps a page it left, with its requests, for the way back.

**Adding a screen**: a route, a handler and a Vue page. The door, `cmd/reel` and `live` stay as they are.

**The build**: the built page is not in git; `make build` embeds it, and Go's checks run without it. They do need Node:
`TestEverySettingHasARow` asks Jig for its keys. While working on the page:
`npm run watch` in `adapters/delivery/laravel` and `reel serve --assets adapters/delivery/laravel/dist`. `make demo` shows runs of a fake executor and never touches the real data directory; the file `demo` in its own keeps the
daemon from carrying those runs out.

## Example

`handlers/runs` loads the run, its nodes and the last 200 events in one transaction and reads the texts of artifacts
after it, because contents never change.

## Rationale

Why there is one door, and why messages are only hints: adr-20261222-one-door-in-front-of-the-daemon. A handler on its
own may be right and still wrong behind the door: `Referrer-Policy: no-referrer` once made an action lead back to
another run. So what crosses both is tested on the real daemon (`adapters/delivery/daemon/serve_test.go`).
