"""Accounting regressions; fixtures are synthetic and never used as evaluation data."""
import importlib.util
from pathlib import Path
import unittest
s=importlib.util.spec_from_file_location('plot_evaluation',Path(__file__).resolve().parents[1]/'scripts/plot_evaluation.py')
m=importlib.util.module_from_spec(s); s.loader.exec_module(m)
class MeasurementTests(unittest.TestCase):
 def report(self):
  return {'schemaVersion':'cluster-brain/evaluation/v1','counts':{'attempts':2},'attempts':[{'id':'a','sourceSha256':'same','durationSeconds':2,'outcome':'failed'},{'id':'b','sourceSha256':'same','durationSeconds':4,'outcome':'complete','measurements':{'costUsd':'0','inputTokens':3,'outputTokens':2}}]}
 def test_missing_is_not_zero(self):
  r=m.summarize('test',self.report())
  self.assertEqual((r['attempts'],r['distinctSnapshots'],r['costCoverage'],r['tokenUsageCoverage']),(2,1,1,1))
  self.assertEqual(r['observedCostUSD'],'0')
  self.assertEqual(r['latencyMedianSeconds'],3)
 def test_all_missing_is_unknown(self):
  doc=self.report(); del doc['attempts'][1]['measurements']
  self.assertIsNone(m.summarize('test',doc)['observedCostUSD'])
 def test_invalid_accounting_rejected(self):
  for cost in ['-1','NaN','Infinity']:
   doc=self.report(); doc['attempts'][1]['measurements']['costUsd']=cost
   with self.assertRaises(ValueError): m.summarize('test',doc)
 def test_rejected_report_cannot_be_plotted(self):
  doc=self.report(); doc['rejected']=[{'code':'invalid'}]
  with self.assertRaises(ValueError): m.summarize('test',doc)
if __name__=='__main__': unittest.main()
