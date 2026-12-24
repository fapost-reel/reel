---
id: adr-20261224-reel-asks-a-gitlab-itself-with-the-token-glab-holds
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/forge/**"
  - "adapters/forge/**"
  - "adapters/runtime/ship/**"
summary: "The address of origin chooses the forge; Reel asks a GitLab over its API with the personal token glab holds, which goes to that server alone and only as the account of the project."
---
# Reel asks a GitLab itself, with the personal token glab holds for the server of origin

## Context

Reel sent work to GitHub alone. The owner asked on 2026-12-22 for the same on GitLab, on gitlab.com and on servers of one's own, and approved this at
the gate on 2026-12-24. Jig does it with commands of `glab`. A server is now named by the project's `origin` and is no constant of
the code, so a token could go to a wrong one. `glab` holds one login for a server, takes a token from the environment or from a repository's own
settings before that login, and cannot tell a request that failed from one whose outcome nobody knows. GitLab carries out a line such as
`/merge` in the text of a merge request, also one made through its API.

## Decision

- **The address of `origin` chooses the forge**, and no setting does. GitHub's adapter is asked first. GitLab's takes `gitlab.com`, a host whose name begins with
  `gitlab.`, one `glab` is signed in to, and an alias of the person's ssh for one of these. Another host is refused with the command that
  signs in to it. Jig's key `forge` is read for `none` alone.
- **Reel asks the API itself.** The token comes from `glab auth git-credential`, through a pipe, each time one is needed, and is kept nowhere.
- **A token goes to the server it was asked for, over https**, never after a redirect and never to the API address `glab` may have.
- **`glab` is run outside any repository with a list of named variables**, none of which holds a token or names a host. The helper by which git asks for the
  token does the same.
- **Only as the account of the project.** Every call asks the server whose the token is and refuses another login. The helper of git compares
  the login too: the project's scripts run between the check and the push.
- **Personal tokens only.** A login through the browser is refused with the command to sign in: its renewal ends the token before it, and Reel, git, Jig and the
  person start `glab` independently of each other.
- **What GitLab would act on is broken in the texts Reel sends**, by a character nobody sees, outside blocks of code: quick actions, references, words that close issues,
  and a title that would make a draft. A line that looks like a quick action is broken inside a block too: GitLab may see the block end earlier than Reel does. What is sent to GitHub stays as it was, byte for byte.
- **The adapter gives the words**, the name of the service, of its pull request and the command that signs in, so that the domain names no service.
- **What the adapter does not know is no answer.** A state of a merge request it has no word for is asked about again and never taken for closed.
- **Reel does not merge on GitLab yet**: at the level Merge the merge request stays open with that reason. Its pipelines and the merge are the task `gitlab-merge`.

It replaces two sentences of adr-20261222-reel-ships-the-work-itself: the token comes from the tool of the forge the project is on, not always from `gh`; and several known
logins ask for a choice only on GitHub, since `glab` holds one for a server.

## Alternatives

- Commands of `glab`, as in Jig: after a broken connection Reel would not know whether a merge took place.
- A token Reel keeps in the Keychain: a form, a store and an expiry of its own, and git would need a helper all the same. It stays possible, one method changes.
- Taking a login through the browser under a lock: the person's own `glab` and Jig's take no lock of Reel's.
- The key `forge` of the team's file to name a GitLab: without a login in `glab` nothing works there, and with one the key adds nothing.

## Consequences

- The person signs in once, with a token of the scopes `api` and `write_repository`; an expired one is told with the command.
- A GitLab under a path of a site, or with its API or ssh on another name, is not supported; `origin` over https helps with the last.
- Each call to a GitLab makes one more request, for the login.
- Whether an account may write is not asked: the role GitLab shows leaves out access through a group the project is shared with, and a refusal by it would stop people who may.
  An account that may not is refused at the push, after the work was done.
- All of it was tried against a server and a `glab` that answer as they are documented to, not against GitLab.
