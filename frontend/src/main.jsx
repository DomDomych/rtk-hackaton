import React from 'react';
import { createRoot } from 'react-dom/client';

function App() {
  return (
    <main>
      <h1>Резерв материалов</h1>
      <p>Стартовая страница проекта.</p>
    </main>
  );
}

createRoot(document.getElementById('root')).render(<App />);
