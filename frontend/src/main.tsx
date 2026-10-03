import React from 'react'
import {createRoot} from 'react-dom/client'
import './style.css'
import App from './App'
import {applyStoredTheme} from './theme'

// Set before the first paint, not inside a React effect — otherwise the
// page would flash the default dark theme for a frame even when the user
// picked light.
applyStoredTheme()

const container = document.getElementById('root')

const root = createRoot(container!)

root.render(
    <React.StrictMode>
        <App/>
    </React.StrictMode>
)
