import { Link } from "react-router-dom";

export function NotFound() {
  return (
    <main className="shell stack">
      <Link to="/home" aria-label="jobOS home"><img src="/jobos.svg" width="40" height="40" alt="jobOS" /></Link>
      <p className="eyebrow">404</p>
      <h1>That page is not here.</h1>
      <p className="muted">Open your workspace or visit ikr.one/jobos.</p>
      <p><Link to="/home">Go to home</Link></p>
      <p><a href="https://ikr.one/jobos">ikr.one/jobos</a></p>
    </main>
  );
}
