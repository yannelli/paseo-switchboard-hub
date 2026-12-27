import {button, dialog, el, field, form, input, modal, notify, select, stamp} from './ui.js'

function copyRow(label, value) {
  const text = el('code', '', value)
  return el('div', 'bar', text, button(label, async () => {
    try {
      await navigator.clipboard.writeText(value)
      notify('Copied')
    } catch {
      getSelection()?.selectAllChildren(text)
      notify('Select the text and copy it manually.')
    }
  }))
}

function nameField(value = '') {
  return input({required: true, value, placeholder: 'review-bot', maxLength: 40, autocomplete: 'off',
    pattern: '[A-Za-z0-9][A-Za-z0-9\\-]{0,39}', title: 'Start with a letter or digit. Use letters, digits and hyphens.'})
}

function status(token) {
  if (token.Status === 'pending') return 'Needs approval'
  if (token.Status === 'paused') return 'Paused'
  if (token.Online) return 'Online'
  return token.LastSeen ? 'Last used ' + stamp(token.LastSeen) : 'Never used'
}

export function tokenSettings(app) {
  const list = el('div', 'stack')
  const panel = el('div', 'stack', copyRow('Copy MCP URL', location.origin + '/mcp'),
    copyRow('Copy hub URL', location.origin), list)
  const client = app.client
  let dashboard, enabled, previous, busy = false
  const current = () => enabled && client === app.client && panel.isConnected

  async function load() {
    try {
      const next = await client.manage({action: 'token-view'})
      if (!current()) return
      dashboard = next
      const buttons = el('div', 'bar', button('New token', create, 'primary'), button('Refresh', load, 'quiet'))
      const rows = next.Tokens.map(token => el('div', 'bar project',
        el('div', '', el('strong', '', token.Name), el('p', 'muted', status(token))),
        button(token.Status === 'pending' ? 'Review' : 'Manage', () => manage(token))))
      list.replaceChildren(buttons, ...(rows.length ? rows : [el('p', 'muted', 'No agent tokens yet.')]))
    } catch {
      if (current()) list.replaceChildren(el('p', 'warning', 'Can’t load tokens.'), button('Retry', load))
    }
  }

  async function change(editor, command, done) {
    if (!current() || busy) return
    busy = true
    const controls = editor.querySelectorAll('button, input, select')
    for (const control of controls) control.disabled = true
    try {
      const result = await client.manage({...command, revision: dashboard.Revision})
      if (!current()) return
      if (editor.isConnected && dialog.open) done(result)
      await load()
    } catch (error) {
      if (!current()) return
      if (error.status === 422) notify('That name is already in use.')
      else {
        if (editor.isConnected) dialog.close()
        await load()
        notify(error.status === 409 ? 'Settings changed. Review the latest token list.' : 'Change unconfirmed. Check the token list.')
      }
    } finally {
      for (const control of controls) control.disabled = false
      busy = false
    }
  }

  function create() {
    const name = nameField()
    const editor = form(() => change(editor, {action: 'agent-token', value: name.value}, result => {
      const receipt = form(() => dialog.close(),
        el('p', '', 'Copy this token now. You can’t view it again.'),
        copyRow('Copy token', result.token),
        dashboard.Strict && el('p', 'muted', 'Approve the token within ten minutes and grant project access.'),
        button('Done', null, 'primary'))
      editor.replaceWith(receipt)
      dialog.querySelector('h2').textContent = name.value.toLowerCase()
      receipt.querySelector('button').focus()
    }), field('Token name', name), button('Generate token', null, 'primary'))
    modal('New token', editor)
    name.focus()
  }

  function manage(token) {
    const editor = el('div', 'stack', el('p', 'muted', status(token)))
    const apply = (action, value, project) => change(editor, {action, id: token.ID, value, project}, () => dialog.close())
    if (token.Status === 'pending') {
      editor.append(el('p', '', 'Approve within ten minutes, then grant project access.'),
        button('Approve', () => apply('approve'), 'primary'))
    } else {
      const name = nameField(token.Name)
      const paused = token.Status === 'paused'
      editor.append(form(() => apply('rename', name.value), field('Token name', name), button('Rename')),
        el('h3', '', 'Project access'))
      for (const project of dashboard.Projects) {
        const options = [['full','Allow'], ['read','Read'], ['off','Deny']]
        const selected = dashboard.Strict ? token.Projects[project] ?? 'off' : token.Overrides?.[project] ?? 'inherit'
        if (!dashboard.Strict) options.unshift(['inherit','Default'])
        const access = select(project, options, selected)
        editor.append(el('div', 'bar', field(project, access), button('Save', () => apply('grant', access.value, project))))
      }
      editor.append(button(paused ? 'Resume' : 'Pause', () => apply(paused ? 'resume' : 'pause')))
    }
    editor.append(button('Revoke', () => {
      editor.replaceChildren(el('p', '', 'Revoke this token and delete its messages?'),
        el('div', 'bar', button('Cancel', () => dialog.close()), button('Confirm revoke', () => apply('revoke'), 'danger')))
    }, 'danger'))
    modal(token.Name, editor)
  }

  panel.update = () => {
    const next = !app.offline && !!app.cache.state.tokenManager
    const state = [next, app.offline, app.cache.state.passkey].join()
    if (previous === state) return
    previous = state
    if (enabled && dialog.open) dialog.close()
    enabled = next
    dashboard = undefined
    if (enabled) {
      list.replaceChildren(el('p', 'muted', 'Loading tokens…'))
      void load()
    } else {
      list.replaceChildren(el('p', 'muted', app.offline ? 'Reconnect to manage tokens.' :
        app.cache.state.passkey ? 'A Paseo admin can enable token management for this browser.' :
          'Add a passkey before requesting token management from a Paseo admin.'))
    }
  }
  return panel
}
