const form = document.querySelector('#query')
const button = form.querySelector('button')
const status = document.querySelector('#status')
const results = document.querySelector('#results')
const columns = document.querySelector('#columns')
const rows = document.querySelector('#rows')

function showStatus(message, error = false) {
  status.textContent = message
  status.toggleAttribute('data-error', error)
}

function displayTable(data) {
  const headings = document.createElement('tr')
  for (const column of data.columns) {
    const heading = document.createElement('th')
    heading.scope = 'col'
    heading.textContent = column
    headings.append(heading)
  }
  columns.replaceChildren(headings)
  const records = document.createDocumentFragment()
  for (const values of data.rows) {
    const record = document.createElement('tr')
    for (const value of values) {
      const cell = document.createElement('td')
      if (value === null) {
        cell.dataset.null = ''
        cell.textContent = 'NULL'
      } else {
        cell.textContent = value
      }
      record.append(cell)
    }
    records.append(record)
  }
  rows.replaceChildren(records)
  results.hidden = false
  if (!data.rows.length) {
    showStatus('表存在，但没有记录。')
  } else {
    showStatus(`已返回 ${data.rows.length} 条记录。${data.truncated ? '部分较长的值仅显示预览。' : ''}`)
  }
}

form.addEventListener('submit', async (event) => {
  event.preventDefault()
  if (button.disabled) return
  const data = new FormData(form)
  const input = {
    host: data.get('host').trim(),
    port: Number(data.get('port')),
    username: data.get('username'),
    password: data.get('password'),
    database: data.get('database'),
    table: data.get('table'),
    tls: data.has('tls'),
  }
  button.disabled = true
  showStatus('正在连接并查询…')
  results.hidden = true
  columns.replaceChildren()
  rows.replaceChildren()
  try {
    const response = await fetch(form.action, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
      cache: 'no-store',
    })
    if (!response.headers.get('Content-Type')?.startsWith('application/json')) {
      showStatus('数据库插件暂不可用，请重试。', true)
      return
    }
    const payload = await response.json()
    if (response.ok) {
      displayTable(payload)
    } else {
      showStatus(payload.error || '查询失败。', true)
    }
  } catch {
    showStatus('无法连接数据库插件，请重试。', true)
  } finally {
    button.disabled = false
  }
})
