"""Run: python -m unittest discover -s tests/database -v (stdlib only)."""
from pathlib import Path
import sqlite3
import unittest

SQL = (Path(__file__).resolve().parents[2] / 'src/database/migrations/00001_init.sql').read_text(encoding='utf-8')
UP, DOWN = SQL.split('-- +goose Down')

class SchemaTests(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(':memory:', isolation_level=None)
        self.db.execute('PRAGMA foreign_keys=ON')
        self.db.executescript('BEGIN;\n' + UP + '\nCOMMIT;')
        self.db.executescript("""
        BEGIN;
        INSERT INTO users VALUES ('u','admin','hash','Admin','Active',1,1);
        INSERT INTO credentials VALUES ('c','SSH',X'01',1,1,1);
        INSERT INTO nodes(id,name,host,ssh_user,credential_id,host_key_fingerprint,created_at,updated_at)
          VALUES ('n','node','localhost','ops','c','SHA256:test',1,1);
        INSERT INTO manifests(id,node_id,name,current_version,created_by,created_at,updated_at)
          VALUES ('m','n','baseline',1,'u',1,1);
        INSERT INTO manifest_versions VALUES ('m',1,'rules: []','',60,'u',1);
        INSERT INTO probe_runs(id,manifest_id,manifest_version,node_id,purpose,status,is_converged,evidence_json,started_at)
          VALUES ('probe','m',1,'n','Periodic','Succeeded',0,'{}',1);
        INSERT INTO incidents(id,node_id,manifest_id,rule_key,latest_probe_id,opened_at,last_seen_at)
          VALUES ('i','n','m','service','probe',1,1);
        INSERT INTO plans(id,incident_id,version,root_cause,created_at) VALUES ('p','i',1,'stopped',1);
        INSERT INTO plan_actions VALUES ('p',1,'restart','systemctl restart demo','MUTATING','{}','{}');
        INSERT INTO executions(id,plan_id,approval_request_id,phase,queue_deadline,created_at)
          VALUES ('e','p','request','Queued',100,1);
        INSERT INTO audit_logs(id,action_type,target_type,outcome,detail_json,created_at)
          VALUES ('a','Approve','Plan','Success','{}',1);
        COMMIT;
        """)

    def tearDown(self):
        self.db.close()

    def rejected(self, sql):
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute(sql)

    def test_event_dedup_and_recurrence(self):
        insert = "INSERT INTO incidents(id,node_id,manifest_id,rule_key,latest_probe_id,opened_at,last_seen_at) VALUES ('i2','n','m','service','probe',2,2)"
        self.rejected(insert)
        self.db.execute("UPDATE incidents SET status='Resolved',resolved_at=2 WHERE id='i'")
        self.db.execute(insert)

    def test_plan_and_execution_uniqueness(self):
        self.rejected("INSERT INTO plans(id,incident_id,version,root_cause,created_at) VALUES ('p2','i',2,'x',1)")
        self.db.execute("UPDATE plans SET status='Rejected' WHERE id='p'")
        self.db.execute("INSERT INTO plans(id,incident_id,version,root_cause,created_at) VALUES ('p2','i',2,'x',1)")
        self.rejected("INSERT INTO executions(id,plan_id,approval_request_id,phase,queue_deadline,created_at) VALUES ('e2','p','r2','Queued',100,1)")

    def test_results_bind_plan_and_sequence(self):
        self.rejected("INSERT INTO action_results VALUES ('e','p',2,'Succeeded',0,'ok',1,2)")
        self.rejected("INSERT INTO action_results VALUES ('e','p',1,'Succeeded',NULL,'ok',1,2)")
        self.db.execute("INSERT INTO action_results VALUES ('e','p',1,'Uncertain',NULL,'',1,NULL)")
        self.rejected("INSERT INTO action_results VALUES ('e','p',1,'Uncertain',NULL,'',1,NULL)")

    def test_foreign_keys_json_states_and_audit(self):
        self.rejected("UPDATE nodes SET credential_id='missing'")
        self.rejected("UPDATE incidents SET status='Bogus'")
        self.rejected("UPDATE probe_runs SET evidence_json='[]'")
        self.rejected("UPDATE probe_runs SET status='Timeout'")
        self.rejected("UPDATE audit_logs SET outcome='Changed'")
        self.rejected("DELETE FROM audit_logs")
        self.assertEqual([], self.db.execute('PRAGMA foreign_key_check').fetchall())
        self.assertEqual('ok', self.db.execute('PRAGMA integrity_check').fetchone()[0])

    def test_memory_confirm_reuse_is_atomic(self):
        self.db.execute("INSERT INTO memories(id,source_incident_id,distillation_key,status,symptom_keywords_json,root_cause,remediation_steps_json,created_at,updated_at) VALUES ('old','i','key1','Active','[]','cause','[]',1,1)")
        self.db.execute("INSERT INTO memories(id,source_incident_id,distillation_key,symptom_keywords_json,root_cause,remediation_steps_json,created_at,updated_at) VALUES ('draft','i','key2','[]','cause','[]',1,1)")
        for expected in (1,0):
            self.db.execute('BEGIN IMMEDIATE')
            changed = self.db.execute("UPDATE memories SET status='Discarded',decision='Reuse',target_memory_id='old' WHERE id='draft' AND status='PendingReview'").rowcount
            if changed:
                self.db.execute("UPDATE memories SET hit_count=hit_count+1 WHERE id='old' AND status='Active'")
            self.db.execute('COMMIT')
            self.assertEqual(expected, changed)
        self.assertEqual(1,self.db.execute("SELECT hit_count FROM memories WHERE id='old'").fetchone()[0])

    def test_populated_down_and_up(self):
        self.db.execute("INSERT INTO manual_reviews(id,incident_id,request_id,reviewer_id,remote_ended,probe_id,evidence,repair_steps_json,created_at) VALUES ('review','i','manual-request','u',1,'probe','verified','[\"manual restart\"]',2)")
        self.db.executescript('BEGIN;\n' + DOWN + '\nCOMMIT;')
        self.assertEqual([], self.db.execute("SELECT name FROM sqlite_master WHERE type='table'").fetchall())
        self.db.executescript('BEGIN;\n' + UP + '\nCOMMIT;')
        self.assertEqual(21, self.db.execute("SELECT count(*) FROM sqlite_master WHERE type='table'").fetchone()[0])

    def test_isolation_survives_lease_expiry_and_verification_failure(self):
        self.db.execute("INSERT INTO node_runtime VALUES ('n',1,NULL,1,'e','timeout',1)")
        self.db.execute("UPDATE node_runtime SET lease_until=0 WHERE node_id='n'")
        self.assertEqual('e', self.db.execute("SELECT isolated_execution_id FROM node_runtime WHERE node_id='n'").fetchone()[0])
        self.db.execute('BEGIN')
        self.db.execute("UPDATE executions SET phase='VerificationFailed',finished_at=2 WHERE id='e'")
        self.db.execute("UPDATE incidents SET status='Escalated' WHERE id='i'")
        self.db.execute('COMMIT')
        self.assertEqual(('VerificationFailed','Escalated'), self.db.execute("SELECT e.phase,i.status FROM executions e JOIN plans p ON p.id=e.plan_id JOIN incidents i ON i.id=p.incident_id").fetchone())

    def test_policy_default_matches_srs(self):
        self.db.execute("INSERT INTO credentials VALUES ('llm','LLM',X'01',1,1,1)")
        self.db.execute("INSERT INTO llm_policies(id,endpoint_url,credential_id,diagnosis_model,reviewer_model,updated_by,updated_at) VALUES (1,'https://example.invalid','llm','diag','review','u',1)")
        self.assertEqual(8,self.db.execute('SELECT max_turns FROM llm_policies').fetchone()[0])

    def test_manual_repair_without_execution_and_idempotency(self):
        insert = "INSERT INTO manual_reviews(id,incident_id,request_id,reviewer_id,remote_ended,probe_id,evidence,repair_steps_json,created_at) VALUES ('review','i','manual-request','u',1,'probe','verified','[\"manual restart\"]',2)"
        self.db.execute(insert)
        self.assertIsNone(self.db.execute("SELECT execution_id FROM manual_reviews WHERE id='review'").fetchone()[0])
        self.rejected(insert.replace("'review'", "'review2'"))
        self.rejected(insert.replace("'review'", "'review3'").replace("'manual-request'", "'request3'").replace("'i'", "'missing'"))
        self.rejected("UPDATE manual_reviews SET repair_steps_json='{}'")

    def test_known_failure_releases_lock_without_isolation(self):
        self.db.execute('BEGIN')
        self.db.execute("UPDATE executions SET phase='PartialFailed',finished_at=2 WHERE id='e'")
        self.db.execute("UPDATE incidents SET status='Escalated' WHERE id='i'")
        self.db.execute("INSERT INTO node_runtime VALUES ('n',1,NULL,1,NULL,NULL,2)")
        self.db.execute('COMMIT')
        changed = self.db.execute("UPDATE node_runtime SET owner_task_id=NULL WHERE node_id='n' AND lease_until < 3 AND isolated_execution_id IS NULL").rowcount
        self.assertEqual(1,changed)
        self.db.execute('BEGIN')
        self.db.execute("INSERT INTO manual_reviews(id,incident_id,execution_id,request_id,reviewer_id,remote_ended,probe_id,evidence,created_at) VALUES ('review','i','e','review-request','u',1,'probe','remote ended; still drifted',3)")
        self.db.execute("UPDATE node_runtime SET isolated_execution_id=NULL,isolation_reason=NULL,lease_until=NULL WHERE node_id='n' AND isolated_execution_id='e'")
        self.db.execute('COMMIT')
        self.assertEqual('PartialFailed',self.db.execute("SELECT phase FROM executions WHERE id='e'").fetchone()[0])

    def test_interactive_incident_requires_no_fake_baseline(self):
        self.db.execute("INSERT INTO incidents(id,node_id,source,initial_message,opened_at,last_seen_at) VALUES ('interactive','n','Interactive','check service',1,1)")
        self.db.execute("INSERT INTO diagnosis_sessions(id,incident_id,node_id,mode,status,max_turns,created_at) VALUES ('session','interactive','n','Interactive','WaitingApproval',8,1)")
        self.db.execute("INSERT INTO probe_runs(id,node_id,purpose,status,is_converged,evidence_json,started_at) VALUES ('manual','n','Manual','Succeeded',1,'{}',1)")
        self.rejected("UPDATE diagnosis_sessions SET incident_id=NULL")
        self.rejected("UPDATE incidents SET source='Drift' WHERE id='interactive'")
        self.rejected("UPDATE probe_runs SET purpose='Periodic' WHERE id='manual'")

    def test_resume_original_session_with_multiple_calls(self):
        import json
        self.db.execute("INSERT INTO diagnosis_sessions(id,incident_id,node_id,mode,status,max_turns,turn_count,context_json,pending_tool_call_id,created_at) VALUES ('s','i','n','Automatic','WaitingApproval',8,3,'[\"prior context\"]','proposal',1)")
        calls=json.dumps([{'id':'a','name':'search_memory'},{'id':'b','name':'exec_readonly_shell'}])
        self.db.execute("INSERT INTO diagnostic_steps(id,session_id,step_no,tool_calls_json,created_at) VALUES ('step','s',3,?,1)",(calls,))
        self.db.execute("UPDATE diagnosis_sessions SET status='Queued',turn_count=0 WHERE id='s' AND status='WaitingApproval'")
        self.assertEqual((0,'["prior context"]'),self.db.execute("SELECT turn_count,context_json FROM diagnosis_sessions WHERE id='s'").fetchone())
        self.assertEqual(2,self.db.execute("SELECT json_array_length(tool_calls_json) FROM diagnostic_steps").fetchone()[0])

    def test_multiple_references_do_not_force_replacement(self):
        for ident in ('old1','old2','draft'):
            self.db.execute("INSERT INTO memories(id,source_incident_id,distillation_key,symptom_keywords_json,root_cause,remediation_steps_json,is_modified,created_at,updated_at) VALUES (?,'i',?,'[]','cause','[]',1,1,1)",(ident,ident))
        self.db.execute("UPDATE memories SET status='Active' WHERE id IN ('old1','old2')")
        for ident in ('old1','old2'):
            self.db.execute("INSERT INTO memory_references VALUES ('draft',?)",(ident,))
        self.db.execute("UPDATE memories SET status='Active',decision='Add' WHERE id='draft'")
        self.assertEqual(3,self.db.execute("SELECT count(*) FROM memories WHERE status='Active'").fetchone()[0])
        self.rejected("UPDATE memories SET target_memory_id='old1' WHERE id='draft'")

if __name__ == '__main__':
    unittest.main()
