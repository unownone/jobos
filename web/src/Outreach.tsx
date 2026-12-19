import { Label, Button, Input, NativeSelect } from "@unownone/destiny";
import { useEffect, useState } from "react";
import { api } from "./api";

type Person = {
  id?: string;
  name: string;
  title?: string;
  company?: string;
  email?: string;
  linkedin_url?: string;
  notes?: string;
  do_not_contact?: boolean;
  job_id?: string;
  other_job_ids?: string[];
};

function links(person: Person) {
  return [...new Set([person.job_id || "", ...(person.other_job_ids || [])].filter(Boolean))];
}

export function usePeople(enabled: boolean) {
  const [people, setPeople] = useState<Person[]>([]);
  const [error, setError] = useState("");
  const [revision, refresh] = useState(0);
  useEffect(() => {
    if (!enabled) return;
    let active = true;
    setError("");
    api<{people: Person[]}>("/api/people").then(data => {
      if (active) setPeople(data.people || []);
    }).catch(err => { if (active) setError(String(err)); });
    return () => { active = false; };
  }, [enabled, revision]);
  return {people, error, reload: () => refresh(v => v + 1)};
}

export function Contacts({job, people, reload}: {
  job: {id: string; company?: string; title?: string};
  people: Person[];
  reload: () => void;
}) {
  const [draft, edit] = useState<Person>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const linked = people.filter(p => links(p).includes(job.id));

  async function save(person: Person, remove = false) {
    const ids = remove ? links(person).filter(id => id !== job.id) : [...new Set([...links(person), job.id])];
    const relation = {job_id: ids[0] || "", other_job_ids: ids.slice(1)};
    const {name, title, company, email, linkedin_url, notes, do_not_contact} = person;
    const fields = {name: name.trim(), title, company, email, linkedin_url, notes, do_not_contact};
    const body = !person.id ? {...fields, ...relation} : person === draft ? fields : relation;
    setPending(true);
    setError("");
    try {
      const path = person.id ? "/api/people/" + encodeURIComponent(person.id) : "/api/people";
      await api(path, {
        method: person.id ? "PATCH" : "POST",
        body: JSON.stringify(body),
      });
      edit(undefined);
      reload();
    } catch (err) { setError(String(err)); }
    finally { setPending(false); }
  }

  return <div className="contacts">
    {linked.map(p => <div key={p.id}>
      <strong>{p.name}</strong> {[p.title, p.company].filter(Boolean).join(" · ")}
      {p.do_not_contact && <strong className="error"> Do not contact</strong>}
      <div>{p.email} {p.linkedin_url && /^https?:\/\//i.test(p.linkedin_url) &&
        <a href={p.linkedin_url} target="_blank" rel="noreferrer">Profile ↗</a>}</div>
      {p.notes && <div className="muted">{p.notes}</div>}
      <Button disabled={pending} onClick={() => edit(p)}>Edit</Button>{" "}
      <Button disabled={pending} onClick={() => void save(p, true)}>Unlink</Button>
    </div>)}
    {!draft ? <div className="row">
      <Button disabled={pending} onClick={() => edit({name: "", company: job.company})}>Add person</Button>
      {people.length > linked.length && <NativeSelect aria-label="Link existing contact" disabled={pending} value="" onChange={e => {
        const p = people.find(p => p.id === e.target.value);
        if (p) void save(p);
      }}>
        <option value="">Link existing…</option>
        {people.filter(p => !linked.includes(p)).map(p => <option key={p.id} value={p.id}>
          {[p.name, p.company, p.email, p.do_not_contact && "Do not contact"].filter(Boolean).join(" · ")}
        </option>)}
      </NativeSelect>}
    </div> : <form onSubmit={e => {e.preventDefault(); void save(draft);}}>
      {draft.id && <small>Changes apply to all linked jobs.</small>}
      {(["name","title","company","email","linkedin_url","notes"] as const).map(field =>
        <Input key={field} aria-label={field} placeholder={field === "linkedin_url" ? "Profile URL" : field}
          required={field === "name"} type={field === "email" ? "email" : field === "linkedin_url" ? "url" : "text"}
          value={draft[field] || ""} onChange={e => edit({...draft, [field]: e.target.value})}/>)}
      <Label><Input type="checkbox" checked={!!draft.do_not_contact} onChange={e => edit({...draft, do_not_contact: e.target.checked})}/> Do not contact</Label>
      <div><Button disabled={pending || !draft.name.trim()}>Save contact</Button>{" "}
        <Button type="button" disabled={pending} onClick={() => edit(undefined)}>Cancel</Button></div>
    </form>}
    {error && <span role="alert">{error}</span>}
  </div>;
}
