const { app, BrowserWindow, Menu, ipcMain, shell } = require('electron')
const fs = require('node:fs')
const path = require('node:path')

const configPath = path.join(app.getPath('userData'), 'settings.json')
let appWindow
let setupWindow

function readConfig() {
  try { return JSON.parse(fs.readFileSync(configPath, 'utf8')) } catch { return {} }
}

function validServerUrl(value) {
  try {
    const url = new URL(value)
    return (url.protocol === 'https:' || (url.protocol === 'http:' && ['localhost', '127.0.0.1'].includes(url.hostname)))
      && !url.username && !url.password
  } catch { return false }
}

function openApp(url) {
  if (appWindow && !appWindow.isDestroyed()) {
    appWindow.loadURL(url)
    appWindow.show()
    return
  }
  appWindow = new BrowserWindow({
    width: 1280, height: 820, minWidth: 900, minHeight: 620,
    backgroundColor: '#09090b',
    autoHideMenuBar: true,
    webPreferences: { contextIsolation: true, nodeIntegration: false, sandbox: true },
  })
  appWindow.webContents.setWindowOpenHandler(({ url: target }) => {
    if (target.startsWith('https://')) void shell.openExternal(target)
    return { action: 'deny' }
  })
  appWindow.webContents.on('will-navigate', (event, target) => {
    const current = new URL(appWindow.webContents.getURL())
    const next = new URL(target)
    if (next.origin !== current.origin) {
      event.preventDefault()
      if (next.protocol === 'https:') void shell.openExternal(target)
    }
  })
  appWindow.on('closed', () => { appWindow = null })
  void appWindow.loadURL(url)
}

function openSetup() {
  if (setupWindow && !setupWindow.isDestroyed()) {
    setupWindow.focus()
    return
  }
  setupWindow = new BrowserWindow({
    width: 520, height: 430, resizable: false, autoHideMenuBar: true,
    title: 'Alisten - 连接服务器',
    webPreferences: { preload: path.join(__dirname, 'preload.cjs'), contextIsolation: true, nodeIntegration: false, sandbox: true },
  })
  setupWindow.loadFile(path.join(__dirname, 'setup.html'))
  setupWindow.on('closed', () => { setupWindow = null })
}

ipcMain.handle('get-settings', () => readConfig())
ipcMain.handle('save-server-url', async (_event, value) => {
  if (typeof value !== 'string' || !validServerUrl(value.trim()))
    throw new Error('请输入有效的 HTTPS 服务器地址；本机测试可使用 localhost。')
  const serverUrl = value.trim().replace(/\/$/, '')
  fs.mkdirSync(path.dirname(configPath), { recursive: true })
  fs.writeFileSync(configPath, JSON.stringify({ serverUrl }, null, 2), { mode: 0o600 })
  openApp(serverUrl)
  setupWindow?.close()
  return true
})

app.whenReady().then(() => {
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    { label: 'Alisten', submenu: [{ label: '连接服务器…', accelerator: 'CmdOrCtrl+,', click: openSetup }, { type: 'separator' }, { role: 'quit' }] },
    { label: '窗口', submenu: [{ role: 'reload' }, { role: 'togglefullscreen' }, { role: 'minimize' }] },
  ]))
  const { serverUrl } = readConfig()
  if (serverUrl && validServerUrl(serverUrl)) openApp(serverUrl)
  else openSetup()
})
app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit() })
app.on('activate', () => { if (BrowserWindow.getAllWindows().length === 0) openSetup() })
