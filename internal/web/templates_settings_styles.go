package web

// settingsCSS styles the panels of the settings page.
const settingsCSS = `
  .account-bar {
    display: flex; gap: 12px; align-items: flex-end; flex-wrap: wrap;
    margin: 6px 0 10px;
  }
  .account-pick { flex: 1; min-width: 240px; }
  .account-actions { display: flex; gap: 8px; flex-wrap: wrap; }
  .toggle-row {
    display: flex; gap: 10px; align-items: flex-start; margin: 14px 0 4px;
    font-size: 13px; line-height: 1.45; cursor: pointer;
  }
  .toggle-row input { margin-top: 3px; }
  #account-add-form {
    border: 1px dashed var(--border); border-radius: var(--radius-md);
    padding: 4px 14px 14px; margin: 8px 0 12px;
  }
  .panel {
    background: var(--surface); border: 1px solid var(--border);
    border-radius: var(--radius-md); padding: 16px 18px; margin-bottom: 12px;
    box-shadow: var(--shadow-sm);
  }
  .panel h2 { margin: 0 0 4px; font-size: 15px; font-weight: 650; }
  .panel .hint { margin: 6px 0 0; color: var(--muted); font-size: 12.5px; }
  .field { display: block; font-weight: 600; font-size: 13px; margin: 14px 0 6px; }
  .input, textarea, select {
    width: 100%; padding: 9px 12px;
    border: 1px solid var(--border-strong); border-radius: var(--radius-sm);
    background: var(--surface-2); color: var(--text); font: inherit; font-size: 14px;
  }
  .input:focus, textarea:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  textarea.code {
    min-height: 320px; resize: vertical;
    font-family: var(--mono); font-size: 12.5px; line-height: 1.5;
  }
  .contract {
    margin: 0; padding: 12px;
    white-space: pre-wrap; word-break: break-word;
    font-family: var(--mono); font-size: 12px; line-height: 1.5;
    color: var(--text-2); background: var(--surface-2);
    border: 1px dashed var(--border-strong); border-radius: var(--radius-sm);
    max-height: 280px; overflow: auto;
  }
  .row { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 14px; }
  .status { margin: 14px 0 0; color: var(--text-2); font-size: 13px; min-height: 18px; }
  .hint a, .help-steps a { color: var(--accent); text-decoration: none; }
  .hint a:hover, .help-steps a:hover { text-decoration: underline; }
  .help-steps { margin: 12px 0 0; padding-left: 22px; color: var(--text-2); font-size: 13.5px; line-height: 1.6; }
  .help-steps li { margin: 0 0 10px; }
  .update-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .update-status { color: var(--muted); font-size: 12.5px; }
  .masked-key {
    padding: 1px 6px; border-radius: 6px;
    background: var(--surface-2); border: 1px solid var(--border);
    font-family: var(--mono); font-size: 12.5px;
  }
  .two { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
  .provider-warning { margin: 10px 0 12px; }
  .quota-line { margin: 8px 0 0; color: var(--muted); font-size: 12.5px; }
  .quota-line.bad { color: var(--high); font-weight: 600; }
  .facts { margin: 10px 0 0; display: grid; gap: 10px; }
  .facts dt { font-size: 12.5px; font-weight: 650; color: var(--text-2); }
  .facts dd { margin: 2px 0 0; font-size: 13px; color: var(--muted); }
  @media (max-width: 640px) {
    .two { grid-template-columns: 1fr; }
    /* Android zooms the page when a focused field is smaller than 16px. */
    .input, textarea, select, textarea.code { font-size: 16px; }
    textarea.code { line-height: 1.45; }
  }
`

const accountSwitchCSS = `
  .select-wrap.account-switch { margin-right: 8px; }
  .account-switch select { max-width: 220px; }
`

// bannerNoteCSS stretches the note banner over both grid columns.
const bannerNoteCSS = ".banner-note { grid-template-columns: 1fr; }"
