const form = document.querySelector('#calculator')
const expression = document.querySelector('#expression')
const result = document.querySelector('#result')
const endpoint = new URL('../api/calculate', import.meta.url)
let request

function show(message, error = false) {
  result.textContent = message
  result.toggleAttribute('data-error', error)
}

function resetResult() {
  request?.abort()
  request = undefined
  show('—')
}

function clear() {
  expression.value = ''
  resetResult()
}

expression.addEventListener('input', resetResult)

form.addEventListener('click', (event) => {
  const button = event.target.closest('button')
  if (!button) return
  if (button.dataset.action === 'clear') {
    clear()
    return
  }
  const start = expression.selectionStart
  const end = expression.selectionEnd
  const key = button.dataset.key
  if (key !== undefined && expression.value.length - (end - start) < expression.maxLength) {
    expression.setRangeText(key, start, end, 'end')
    resetResult()
  } else if (button.dataset.action === 'backspace') {
    expression.setRangeText('', start === end ? Math.max(0, start - 1) : start, end, 'end')
    resetResult()
  }
})

form.addEventListener('keydown', (event) => {
  if (event.isComposing) return
  if (event.key === 'Escape') {
    event.preventDefault()
    clear()
  } else if ((event.key === 'Enter' || event.key === '=') && event.target === expression) {
    event.preventDefault()
    form.requestSubmit()
  }
})

form.addEventListener('submit', async (event) => {
  event.preventDefault()
  request?.abort()
  const current = new AbortController()
  request = current
  show('正在计算…')
  try {
    const response = await fetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ expression: expression.value }),
      signal: current.signal,
    })
    const data = await response.json()
    if (request === current) {
      if (response.ok && typeof data.result === 'string') {
        show(data.result)
      } else {
        show(typeof data.error === 'string' ? data.error : '计算失败，请重试。', true)
      }
    }
  } catch {
    if (request === current) show('无法连接计算服务，请重试。', true)
  } finally {
    if (request === current) request = undefined
  }
})
