"""Analytics ML package: training-data foundation + PyTorch models (Stage 2A + 2B).

- synth.py   : deterministic synthetic data generator (labeled)
- extract.py : production-DB → training extract (labeled)
- datasets.py: train/val/test splits, encoders, class weights
- models.py  : FraudClassifier, DemandForecaster, ZoneGNN (CPU-first, <500k params)
- train.py   : training loops with early stopping, honest metrics, provenance
- infer.py   : CPU inference with torch.no_grad, latency budget, ModelNotFound
- finetune.py: continual fine-tuning with append-only metrics history
"""
