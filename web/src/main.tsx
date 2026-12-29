import React from 'react'
import ReactDOM from 'react-dom/client'
import App from './App'
import './index.css'
import { initSessionTokenFromUrl } from './api/client'

// Strip ?token=... from URL immediately and store in memory as fallback
initSessionTokenFromUrl()

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>
)
