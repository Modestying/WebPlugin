const result = document.querySelector('#result')
const button = document.querySelector('#call')

async function callAPI() {
  button.disabled = true
  result.textContent = '正在调用…'
  try {
    const response = await fetch(new URL('../api/hello', import.meta.url))
    if (!response.ok) throw new Error(`HTTP ${response.status}`)
    const { message, version } = await response.json()
    result.textContent = `${message}（版本 ${version}）`
  } catch (error) {
    result.textContent = `调用失败：${error.message}`
  } finally {
    button.disabled = false
  }
}

button.addEventListener('click', callAPI)
void callAPI()
