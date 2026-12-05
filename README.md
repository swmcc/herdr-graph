# 🕸️ herdr-graph

**My agents as a live graph in the browser: who needs me, and what connects them.**

A [herdr](https://herdr.dev) plugin. Projects are hubs, agents sit around them, and topics
link agents across projects when their task titles share a word. Agents waiting on you
ripple amber, working ones pulse, and finished ones stay marked until you look at them.

<img src="docs/screenshot.png" alt="The graph: projects shown as their Space icons, agents around them coloured by state, topics such as #orders and #resumed-session linking agents across projects, and an overview card listing the three agents waiting for input">

<sub>Taken with <code>make demo</code>, so the projects are made up.</sub>

## What you get

- **Who needs me.** Click the summary at the top for the agents waiting for input, longest
  first, and the ones that finished since you last looked. The tab title shows the waiting
  count, and *Who needs me* dims everything else on the graph.
- **Jump straight there.** Double-click an agent, or press *Jump to this agent*, and herdr
  focuses its pane.
- **Topics.** Words shared by two or more task titles become topic nodes, so you can see
  three agents all poking at MCP in different projects. Stuck `claude --resume` sessions
  cluster on `#resumed-session`. Topics are only as good as your terminal titles: agents
  titled just "Claude Code" don't join any.
- **Related projects.** `swanson` and `swanson-web` are linked, as is anything named
  `<name>-<suffix>`.
- **Live.** The page updates over a stream about once a second. No credits, no LLM calls:
  it only reads `herdr agent list`.

## Keys and mouse

| | |
|---|---|
| drag a node | move it |
| drag the background | pan |
| scroll | zoom |
| click | inspect a node and highlight its links |
| double-click an agent | focus it in herdr |
| `/` or `⌘K` | search agents, projects and topics |
| `+` / `-` | make icons, nodes and labels bigger or smaller |
| `0` | reset the size |
| `Esc` | close search or the card |

## Install

```bash
herdr plugin install swmcc/herdr-graph
```

This downloads the prebuilt binary for your machine (macOS or Linux, Intel or ARM) and
checks it against the release checksums. If that fails and Go 1.25+ is installed, it
builds from source instead.

To work on it locally:

```bash
git clone https://github.com/swmcc/herdr-graph.git
cd herdr-graph
make link
```

Then run **Graph: open in browser** from herdr's command palette, or bind it in
`~/.config/herdr/config.toml`:

```toml
[[keys.command]]
key = "prefix+shift+g"
type = "plugin_action"
command = "swmcc.graph.open"
description = "agent graph"
```

## How it works

herdr plugins can't run daemons, so the action runs `herdr-graph open`, which starts a small
server on `127.0.0.1:7777` (or a free port, if something else has that one) if one isn't
running, and opens the page. The server polls herdr
once a second and exits by itself ten minutes after the last page closes.

herdr reports `working`, `idle` and `blocked`. *Finished* is worked out here: an agent that
went from working to idle and that you haven't focused since. *Last viewed* is when herdr
last reported the agent as focused, so it starts counting from when the server started.

The server answers only on localhost, refuses requests with any other `Host`, and refuses
cross-site writes, so other web pages can't focus your agents.

Set `HERDR_GRAPH_ADDR` to use another address. Logs go to the plugin's state directory, or
your temp directory when run by hand.

## Development

```bash
make serve   # run against your real herdr at http://127.0.0.1:7777
make demo    # made-up agents, no herdr needed
make test
make tools   # once: staticcheck and govulncheck at pinned versions
make check   # tests, vet, staticcheck and govulncheck
```
