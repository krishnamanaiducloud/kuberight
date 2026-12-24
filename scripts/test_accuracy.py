import contextlib
import io
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from accuracy import Journal, subjects
from accuracy_lab import HORIZONS, inspect_lab


class CampaignTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.state = Path(tmp.name)
        self.identity = {'runId': 'fixture', 'candidate': 'a'*40, 'inputs': {'fixture': 'abcd'},
                         'cluster': 'test', 'workloads': [{'uid': 'pod-1'}]}
        self.record = Journal(self.state, self.identity, False)

    def write(self, name, folder):
        (folder / 'output').write_text(name)
        return {'stage': name}

    def test_failed_stage_resumes_without_repeating_pass(self):
        attempts = []

        def fail(name, folder):
            attempts.append(name)
            raise ValueError('intentional fault')

        with contextlib.redirect_stderr(io.StringIO()), contextlib.redirect_stdout(io.StringIO()):
            self.record.stage('source', self.write)
            self.record.stage('checks', fail)
            self.record.stage('install', self.write)
            self.assertEqual(self.record.data['stages']['install']['status'], 'blocked')
            resume = Journal(self.state, self.identity, True)
            resume.stage('source', fail)
            resume.stage('checks', self.write)
        self.assertEqual(attempts, ['checks'])
        self.assertTrue(resume.passed('checks'))
        self.assertEqual(resume.data['attempts'][0]['status'], 'failed')

    def test_stale_inputs_are_rejected(self):
        for key in self.identity:
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, 'inputs'):
                Journal(self.state, {**self.identity, key: 'changed'}, True)
        with self.assertRaises(ValueError):
            Journal(self.state, self.identity, False)

    def test_changed_or_missing_results_are_rejected(self):
        with contextlib.redirect_stdout(io.StringIO()):
            self.record.stage('source', self.write)
        file = self.record.directory('source') / 'output'
        file.write_text('stale')
        with self.assertRaisesRegex(ValueError, 'evidence'):
            Journal(self.state, self.identity, True)
        file.unlink()
        with self.assertRaisesRegex(ValueError, 'evidence'):
            Journal(self.state, self.identity, True)

    def test_local_only(self):
        lab = {'context': 'kind-test', 'api': 'https://external.example.org'}
        with patch('accuracy_lab.subprocess.check_output', return_value='kind-test'):
            with self.assertRaisesRegex(ValueError, 'Loopback'):
                inspect_lab(lab)
        with patch('accuracy_lab.subprocess.check_output', return_value='other'):
            with self.assertRaisesRegex(ValueError, 'Kind'):
                inspect_lab(lab)

    def test_scale_change_is_not_a_new_subject(self):
        case = {'workload': 'worker', 'replicas': 1, 'uid': 'a'}
        self.assertEqual(subjects([case]), subjects([dict(case, replicas=3)]))
        self.assertNotEqual(subjects([case]), subjects([dict(case, uid='b')]))

    def test_all_requested_horizons(self):
        self.assertEqual(len(HORIZONS), 9)
        scale = {'m': 60, 'h': 3600, 'd': 86400}

        def seconds(value):
            return int(value[:-1]) * scale[value[-1]]

        for label, (steps, cadence) in HORIZONS.items():
            self.assertEqual(seconds(label), steps * seconds(cadence))
