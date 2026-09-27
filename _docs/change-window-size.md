# Changing the main window's size modes

The main window has three size modes (`Config.WindowSize`: `big` / `middle` /
`small`). Their dimensions are defined in **three places that must agree**.
Nothing checks this, and a mismatch shows up only as a window that is a few
pixels too tall or short, or that jumps when it starts.

| Where | What |
| --- | --- |
| `_cmd/kue/main.go` | Initial `width, height` switch, used before the frontend loads |
| `_cmd/kue/frontend/src/MainWindow.tsx` | `WINDOW_SIZES` (`width`, `compact` height), plus `EXPANDED_WINDOW_HEIGHT`, `COLLAPSED_RESULTS_EXTRA`, `EXPANDED_MIN_LIST_HEIGHT`, `MIN_WINDOW_WIDTH` |
| `_cmd/kue/frontend/public/style.css` | Size-mode variables in `:root` (big) and `:root[data-window="main"][data-size="middle"/"small"]`: `--search-font`, paddings, `--app-pad-left`, … |

Current values: `big` 1000×62, `middle` 760×45, `small` 560×39. The expanded
height is 760 in every mode, because the results text is the same size in all
of them.

## Constraints

- **The compact height is derived from the CSS.** It equals the search row's
  font × 1.2 line-height + 2 × vertical padding + 2px border, minus a pixel
  or two. `.app` has no vertical padding, only left. So change the CSS
  variables first, then recompute the height.
- **39px is the practical Windows minimum window height.** `small` mode's
  paddings are sized to fill exactly 39px. A smaller `compact` value won't
  shrink the window; it only makes the layout and the window disagree.
- The `small` mode lays the close/settings buttons out side by side instead
  of stacked (`.icon-btn-stack` override in `style.css`). Recheck that if
  `small`'s height changes.
- `middle` and `small` must stay the only non-default values.
  `normalizeSizeMode` (TSX) and `main.go`'s `switch` treat anything else,
  including `""`, as `big`.

## Adding or removing a mode

Beyond the three places above, also update:

- `WINDOW_SIZE_MODES` and the Size radio in `SettingsWindow.tsx`;
- `SizeMode` / `normalizeSizeMode` in `MainWindow.tsx`;
- the `WindowSize` doc comment in `internal/settings/settings.go`;
- `_cmd/kue/AGENTS.md` (Main-window geometry).

Removing a mode needs a decision about saved configs that still name it.
Today they would fall back to `big`.

## Verify

Run `task dev` from `_cmd/kue/` and, for each mode:

- start the app in that mode and check that it doesn't bounce on the first
  resize;
- go from compact to a search, then collapse and expand the results, and
  check the heights;
- switch modes live from the settings window.
