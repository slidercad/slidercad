# Using SliderCAD with an AI Agent

SliderCAD does not write models itself: an AI coding agent such as Claude Code,
Codex, Cursor or GitHub Copilot writes them, and SliderCAD turns them into
sliders and a live preview. This page covers setting your agent up and asking it
for a part. It names what to look for rather than where to click, because agents
rename their modes and menus often.

## 1. Install the skill

The `slidercad-modeling` skill teaches an agent the model contract, components,
`presets.json` and the `build123d` API. It ships inside the app: the setup
wizard's **AI Agent** step installs it for the agents it finds, and **Settings →
AI Agents** can install or update it at any time. SliderCAD tells you when an
update ships a newer skill.

## 2. Open the AI Agent pane

The desktop app can run your agent beside your model. Click the robot icon in
the dock at the left of the window, or press **Ctrl+4** (**⌘4** on macOS), and
pick your agent. From then on it starts when you open the pane. It works in the
library of the model you have open, or in your own library when that one is
read-only. The menu at the agent's name starts it in another library, switches
to another agent you have used, or goes on with the last conversation, for when
SliderCAD closed before it was finished. **Other Agents…** there lists every
agent found.

The pane runs the agent's command-line program, with the account and settings
you already use there. It finds Claude Code, Codex, Gemini CLI, Antigravity,
GitHub Copilot, Cursor and OpenCode. If yours is missing, install its
command-line version, check that it starts in a terminal, and press **Look for
Agents** in that list.

- **Edit Model…** asks for a change to the model you have open. Say what should
  be different, and SliderCAD adds the model's file, its preset and the values
  you changed. **Ask** sends your agent the request you see.
- **New Model…** asks for a new part in the same way. For everything after that,
  type in the terminal.
- **The agent knows which model you have open**, with the preset and values on
  screen, so _"make the walls thicker"_ or _"save this as a preset"_ is enough.
  This works for an agent outside SliderCAD too, while SliderCAD is running. It
  sees and edits your own presets as well as the library's. They are in
  SliderCAD's settings folder, outside the library, so some agents ask before
  they change one.
- **Shift+Enter** starts a new line. **Ctrl+C** copies selected text, and
  interrupts the agent when none is selected.
- Collapsing the pane leaves the agent working. A dot on its icon means the
  agent rang or ended. Closing SliderCAD ends it.
- **New session** starts over in the same library.
- When SliderCAD has a newer skill than your agent, the pane says so, and
  **Update** installs it. Claude Code and Codex use it from your next message.
  For the others, the pane then offers a new session.

Most agents ask whether you trust the folder the first time. The pane is a
terminal and no more: SliderCAD adds no limits, and what the agent may do is set
in the agent itself. Some ask before each change. Others start out working
without asking, which can include files outside your library. If you want to be
asked first, look for the permission or approval mode in your agent's settings.

### Using an agent outside SliderCAD

An agent in its own app, your editor or a terminal works as well. Open the
folder that holds your libraries, `slidercad` in your Documents folder (or in
your home folder if there is no Documents folder). It contains:

- `my-models/`, your own library, where new models go;
- `slidercad-models/` and `demo/`, which the agent reads as worked examples;
- an `AGENTS.md` telling the agent to write only in your own library and to
  treat the downloaded ones as read-only.

If your libraries live somewhere else, open the library you want new models in.
Right-click a library in SliderCAD's explorer and choose **Reveal in Finder**
(**Explorer** on Windows, **File Manager** on Linux) to see where it is.

## 3. Use the agent's coding mode and a capable model

Use the mode that can read and edit files on your computer, usually called
_agent_, _code_ or _workspace_ mode. A plain chat can't see your folder or the
skill. When creating a new model, choose a capable model rather than a fast or
budget one: getting geometry right takes reasoning.

## 4. Check the skill loaded

Ask your agent _"Which SliderCAD skill do you have?"_ It should name
`slidercad-modeling`. If it doesn't, check that the skill is installed for that
agent in **Settings → AI Agents**, then start a new session.

## 5. Ask for a part

Start with a request like this one. In an empty library, **Ask your AI agent for
one…** writes it for you with the library's name filled in:

```text
Use the slidercad-modeling skill to make a new SliderCAD model in <your library>, following the AGENTS.md there.
The part: [what it is, what it holds or attaches to, and its rough size].
Before writing code, suggest which dimensions should be adjustable and ask me to confirm.
```

A good request says three things: **what the object is**, **what it has to fit**
(a screw, a shelf, a phone, your printer's tolerance), and **what you'll want to
change later**. You don't need to know CAD terms, and you don't need to know
which values should be sliders: the agent will propose a list and ask.

| Weak                  | Better                                                                                                                                                               |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| _"Make a cable clip"_ | _"A clip that holds a 6 mm cable against the underside of a desk, screwed on with one M4 screw. I want to change the cable size and how far it sits from the edge."_ |
| _"A bottle holder"_   | _"A caddy for 3 bottles in a row, about 70 mm across each. Make the number of bottles, their diameter and the wall height adjustable."_                              |
| _"Spacer"_            | _"A round spacer for an M5 bolt. Outer diameter, height and hole clearance should all be sliders, with a countersunk version as a preset."_                          |

Then try the sliders in SliderCAD, print, and ask the agent for changes in the
same session: _"the clip is too tight on the cable, add 0.3 mm clearance"_.

## Using the ChatGPT app

Only the ChatGPT desktop app's **Codex** view loads the skill. Chat and Work can
open your folder, but they don't load skills from it, so they write models
without SliderCAD's guidance.

1. In SliderCAD's **Settings → AI Agents**, install the skill for **Codex /
   ChatGPT**.
2. In ChatGPT, create a project and add SliderCAD's folder under **Source
   folders**.
3. Switch to **Codex** from the top-left menu, then start a chat with **+ → Work
   in a project** and pick that project.

## Installing the skill by hand

Copy the whole `slidercad-modeling` folder (from
[`skills/`](../skills/slidercad-modeling/), or **Download `.zip`** in a
SliderCAD server's **Settings → AI Agents**) into your agent's global skills
folder:

| Agent           | Folder                                           |
| :-------------- | :----------------------------------------------- |
| Claude Code     | `~/.claude/skills/slidercad-modeling/`           |
| Antigravity     | `~/.gemini/config/skills/slidercad-modeling/`    |
| Codex / ChatGPT | `~/.codex/skills/slidercad-modeling/`            |
| Cursor          | `~/.cursor/skills/slidercad-modeling/`           |
| GitHub Copilot  | `~/.copilot/skills/slidercad-modeling/`          |
| Windsurf        | `~/.codeium/windsurf/skills/slidercad-modeling/` |
| Shared          | `~/.agents/skills/slidercad-modeling/`           |

Cursor, Codex, GitHub Copilot, Windsurf and Gemini CLI also read
`~/.agents/skills/`, so installing both there and into one of those agents
leaves two copies. Claude Code and Antigravity use their own folders. On
Windows, `~` is `%USERPROFILE%`.

**Keeping a skills folder as a symlink?** SliderCAD never writes through a
directory link, so if `~/.claude/skills` (or any other target folder) is a
symlink or Windows junction, **Settings → AI Agents** flags and skips it, and
installs refuse with `refusing to write through symlink: <path>`. Following the
link would put the files somewhere other than the path the panel showed you. Use
**Add folder…** under **Custom folders** and pick the real folder the link
points at; every agent linked to it then sees the skill, and SliderCAD tracks
that folder for updates. Removing a custom folder from the list never deletes
files on disk.
