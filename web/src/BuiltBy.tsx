export function BuiltBy({ className }: { className?: string }) {
  return (
    <p className={className}>
      Made with love by <a href="https://ikr.one/">ikr.one</a>
      {" · "}
      <a href="https://github.com/unownone/jobos">GitHub</a>
    </p>
  );
}

export function PublicSites({ className }: { className?: string }) {
  return (
    <p className={className}>
      <a href="https://resumes.ikr.one/">Resume AI</a>
      {" · "}
      <a href="https://resume.ikr.one/">Prosume</a>
      {" · "}
      <a href="https://hire-a-cat.com/">Hire a Cat</a>
    </p>
  );
}
