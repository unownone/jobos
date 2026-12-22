export function BuiltBy({ className }: { className?: string }) {
  return (
    <p className={className}>
      Made with love by <a href="https://ikr.one/">ikr.one</a>
      {" · "}
      <a href="https://github.com/unownone/jobos">GitHub</a>
    </p>
  );
}
