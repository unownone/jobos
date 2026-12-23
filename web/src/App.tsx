import { Navigate, Route, Routes } from "react-router-dom";
import {
  AdminSignup,
  Data,
  Gate,
  Home,
  Integrations,
  Login,
  Loops,
  Memory,
  Onboarding,
  Shell,
  Skills,
  Users,
} from "./hub";
import { Agents } from "./Agents";
import { NotFound } from "./public";
import { PostHogPageviews } from "./analytics/PostHogPageviews";

export default function App() {
  return (
    <>
      <PostHogPageviews />
      <Routes>
        <Route path="/" element={<Navigate replace to="/home" />} />
        <Route path="/start" element={<Navigate to="/home" replace />} />
        <Route path="/login" element={<Login />} />
        <Route path="/signin" element={<Login />} />
        <Route path="/admin/signup" element={<AdminSignup />} />
        <Route path="/home" element={<Gate>{(me) => <Home me={me} />}</Gate>} />
        <Route path="/board" element={<Gate>{(me) => <Home me={me} board />}</Gate>} />
        <Route path="/agents" element={<Gate>{(me) => <Shell me={me} wide><Agents /></Shell>}</Gate>} />
        <Route path="/loops" element={<Navigate to="/admin/loops" replace />} />
        <Route path="/admin/loops" element={<Gate>{(me) => <Loops me={me} />}</Gate>} />
        <Route path="/profile" element={<Gate>{(me) => <Onboarding me={me} />}</Gate>} />
        <Route path="/onboarding" element={<Gate>{(me) => <Onboarding me={me} />}</Gate>} />
        <Route path="/admin" element={<Gate>{(me) => <Integrations me={me} />}</Gate>} />
        <Route path="/admin/users" element={<Gate>{(me) => <Users me={me} />}</Gate>} />
        <Route path="/admin/data" element={<Gate>{(me) => <Data me={me} />}</Gate>} />
        <Route path="/admin/skills" element={<Gate>{(me) => <Skills me={me} />}</Gate>} />
        <Route path="/admin/memory" element={<Gate>{(me) => <Memory me={me} />}</Gate>} />
        <Route path="*" element={<NotFound />} />
      </Routes>
    </>
  );
}
