const editor = document.querySelector('#editor')
const status = document.querySelector('#status')
const notes = document.querySelector('#notes')
const cancel = document.querySelector('#cancel')
const submit = editor.querySelector('[type="submit"]')
const api = new URL('../api/', import.meta.url)
let editing = null
let busy = false

function show(message, error = false) {
  status.textContent = message
  status.toggleAttribute('data-error', error)
}

function setEditing(id) {
  editing = id
  submit.textContent = id == null ? '新增记录' : '保存修改'
  cancel.hidden = id == null
}

cancel.addEventListener('click', () => {
  editor.reset()
  setEditing(null)
})

async function request(path, options = {}) {
  const response = await fetch(new URL(path, api), {
    ...options,
    headers: { 'Content-Type': 'application/json', ...options.headers },
    cache: 'no-store',
  })
  if (response.status === 204) return null
  const payload = await response.json()
  if (!response.ok) throw new Error(payload.error || '操作失败')
  return payload
}

async function refresh() {
  const data = await request('notes')
  const rows = document.createDocumentFragment()
  for (const item of data.notes) {
    const row = document.createElement('tr')
    const title = document.createElement('td')
    const body = document.createElement('td')
    const actions = document.createElement('td')
    title.textContent = item.title
    body.textContent = item.body
    const edit = document.createElement('button')
    const remove = document.createElement('button')
    edit.type = 'button'
    remove.type = 'button'
    edit.className = 'secondary'
    remove.className = 'danger'
    edit.textContent = '编辑'
    remove.textContent = '删除'
    edit.addEventListener('click', () => {
      editor.elements.title.value = item.title
      editor.elements.body.value = item.body
      setEditing(item.id)
      editor.elements.title.focus()
    })
    remove.addEventListener('click', () => removeNote(item))
    const group = document.createElement('div')
    group.className = 'row-actions'
    group.append(edit, remove)
    actions.append(group)
    row.append(title, body, actions)
    rows.append(row)
  }
  notes.replaceChildren(rows)
  if (!data.notes.length) show('还没有记录。填写标题后点击新增。')
  else show(`共 ${data.notes.length} 条记录，按编号倒序显示最近 50 条。`)
}

async function removeNote(item) {
  if (busy || !window.confirm(`删除「${item.title}」？`)) return
  busy = true
  try {
    await request(`notes/${item.id}`, { method: 'DELETE', headers: {} })
    if (editing === item.id) {
      editor.reset()
      setEditing(null)
    }
    await refresh()
  } catch (error) {
    show(error.message, true)
  } finally {
    busy = false
  }
}

editor.addEventListener('submit', async (event) => {
  event.preventDefault()
  if (busy) return
  busy = true
  submit.disabled = true
  const payload = { title: editor.elements.title.value, body: editor.elements.body.value }
  try {
    if (editing == null) await request('notes', { method: 'POST', body: JSON.stringify(payload) })
    else await request(`notes/${editing}`, { method: 'PUT', body: JSON.stringify(payload) })
    editor.reset()
    setEditing(null)
    await refresh()
  } catch (error) {
    show(error.message, true)
  } finally {
    busy = false
    submit.disabled = false
  }
})

try {
  const info = await request('info', { headers: {} })
  const tls = info.tls ? '，已启用 TLS' : ''
  document.querySelector('#connection').textContent = `数据库连接在编译时嵌入：${info.host}:${info.port} / ${info.database}${tls}`
  await refresh()
} catch (error) {
  show(error.message, true)
  document.querySelector('#connection').textContent = '数据库连接写在 dbconfig.json，并在编译时嵌入插件。'
}
