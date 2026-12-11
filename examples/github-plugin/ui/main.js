const form = document.querySelector('#settings')
const status = document.querySelector('#status')
const button = form.querySelector('button')

function show(message, error = false) {
  status.textContent = message
  status.toggleAttribute('data-error', error)
}

form.querySelector('[data-reveal]').addEventListener('change', (event) => {
  form.elements[event.target.dataset.reveal].type = event.target.checked ? 'text' : 'password'
})

async function load() {
  try {
    const response = await fetch(form.action, { cache: 'no-store' })
    if (!response.ok) {
      show('暂时无法读取配置。', true)
      return
    }
    const config = await response.json()
    let saved = false
    for (const element of form.elements) {
      if (element.name && typeof config[element.name] === 'string') {
        element.value = config[element.name]
        saved = saved || config[element.name] !== ''
      }
    }
    show(saved ? '已显示上次保存的配置。' : '尚未保存配置。')
  } catch {
    show('无法连接宿主配置服务。', true)
  }
}

form.addEventListener('submit', async (event) => {
  event.preventDefault()
  if (button.disabled) return
  const values = {}
  for (const element of form.elements) {
    if (element.name) values[element.name] = element.value
  }
  button.disabled = true
  show('正在保存…')
  try {
    const response = await fetch(form.action, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(values),
    })
    const payload = await response.json()
    if (!response.ok) {
      show(payload.error || '保存失败。', true)
      return
    }
    show('配置已保存。移除插件后再次安装，这些内容仍会显示。')
  } catch {
    show('无法连接宿主配置服务。', true)
  } finally {
    button.disabled = false
  }
})

void load()
