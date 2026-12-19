# VALTIS_NEXT UX Details Checklist (PHASE V4)

Short verification checklist of desktop UX micro-details implemented in `VALTIS_NEXT`.

## V4.1 Tooltips
- Custom portal `Tooltip` (`frontend/src/components/ui/Tooltip.tsx`): `#1E1E1E` background, `#262626` border, `#EDEDED` text, arrow, 300ms hover delay, immediate keyboard focus trigger, automatic viewport edge clamping/flip.
- Replaced all native `title=` attributes across `frontend/src` (`grep` = 0).
- Shortcut hints shown directly in tooltips (`Ctrl+K`, `Ctrl+,`, `Ctrl+Shift+C`, `Ctrl+R`, `Ctrl+C`, `Esc`).
- Latency cells show raw probes, median, jitter, cache source (`live`/`cached`), and timestamp.
- Protocol labels, country flags, chart hover points, and settings fields have contextual tooltips.

## V4.2 Notifications (Toast + Windows Native + Rate Limit)
- In-app `Toaster.tsx` + `useToastStore.ts`: bottom-right above StatusBar, max 3 stacked, 4s autodismiss (8s for errors, 2s for copy), 5 kinds (`success`, `error`, `warn`, `info`, `copy`), inline action buttons (`[Диагностика]`, `[Подробнее]`), `role="status"` and `aria-live="polite"`.
- Windows native notifications via `Shell_NotifyIconW` (`NIF_INFO`) in `backend/platform/windows/notify_windows.go` (zero registry writes, zero external LOLBin processes).
- Per-type 30s anti-spam rate limiter in `backend/core/notifications_service.go` (covered by `TestNotificationRateLimitAndDefaults`).
- Settings panel `Advanced -> Уведомления`: Toast always ON, Windows notifications default ON, Sound effects default OFF, Tray notifications default ON, plus per-event toggles.

## V4.3 Context Menus (Right-Click)
- Accessible portal `ContextMenu.tsx` (`role="menu"`, `role="menuitem"`, `ArrowUp`/`ArrowDown`/`Enter`/`Esc`).
- Server row: Connect, Ping (Full probe), Copy config URI, Copy name, Set icon, Inline rename, Add tag/group, Font & divider style, Move to 7-day archive.
- Subscription header: Refresh, Pin/Unpin, Collapse/Expand, Collapse all, Delete subscription (opens `ConfirmModal`).
- Empty list area: Add subscription/key, Paste from clipboard.

## V4.4 Keyboard Shortcuts & Command Palette
- Global shortcuts: `Ctrl+K` (Command Palette), `Ctrl+,` (Advanced settings), `Ctrl+Shift+C` (Connect/Disconnect), `Ctrl+R` (Refresh subscriptions), `Ctrl+Q` (Quit with confirmation when connected), `Esc` (Close modal/palette/settings).
- Server list shortcuts: `ArrowUp`/`ArrowDown` navigation, `Enter` connect, `Ctrl+C` copy selected URI.
- `CommandPalette.tsx` fuzzy searches actions, settings tabs, and all user locations.
- Reference list in `Advanced -> Горячие клавиши`.

## V4.5 Copy / Paste Feedback
- Unified `copyWithToast()` helper (`frontend/src/utils/clipboard.ts`) with `navigator.clipboard.writeText` and `document.execCommand('copy')` fallback plus silent copy toast.
- Hover Copy icon on every server row.

## V4.6 Empty / Loading / Error States
- Empty states with direct CTAs: no subscriptions (`[Добавить подписку]`, `[Вставить из буфера]`), empty search/filter (`[Сбросить фильтр]`), empty stats, unrun leak tests (`[Запустить leak test]`).
- Loading states: 5-row shimmer skeleton on initial server list load, skeleton PingChart, diagnostics step progress bar, streaming Full Probe skeletons.
- Actionable error banner with `[Диагностика]`, `[Повторить]`, `[Обновить]`, and `[Попробовать ANCHOR]` protocol fallback CTA.

## V4.7 & V4.8 States & Transitions
- Consistent hover, active press, disabled reason tooltips, and 2px `#00FFFF` `:focus-visible` outline.
- 160ms page fade+slide (8px), 200ms modal enter, 200ms toast slide-in, 200ms subscription collapse transition, zero idle pulsing or infinite loop animations (orbital ring runs strictly while connecting).
- Compact collapsible `RouteMapStage.tsx` (`h-[104px]`) with crisp regional/national borders and `3D | 2D` + hide/show toggle persisted in `localStorage`.

## V4.9 Status Bar
- Persistent 24px `StatusBar.tsx` showing version, active tunnel mode/port, live connection status/server/latency, and quick buttons to `Логи` and `Диагностика`.

## V4.10 Accessibility
- `aria-label` on icon buttons, `role="switch"` + `aria-checked` on toggles, `role="dialog"` + `aria-modal="true"` on all modals, `aria-busy` on loaders, full `Tab` keyboard traversal.

## V4.11 Sound Effects
- Optional embedded PCM WAV clips (`frontend/src/utils/sounds.ts`) for Connect click, Connected chime, and Error tone (default OFF).

## V4.12 Windows System Tray
- Custom VALTIS V-globe tray icon, live tooltip (`VALTIS · Подключено · <server>`), double-click to show window, disabled status header, Connect/Disconnect toggle, Show Window, `Быстрое переключение` top-5 fastest servers submenu, Settings navigation, and clean Quit.
