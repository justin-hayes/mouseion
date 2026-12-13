"""Load Hugging Face models from the provisioned cache only.

The serving process loads only the models ``nlp-init`` provisioned into the
``HF_HOME`` volume and must never call the Hub (ADR 0073). ``transformers`` and
``huggingface_hub`` read their offline flags once, when they are imported, so
:mod:`mouseion_nlp.server` imports this module before Stanza (which imports
both). Importing this module turns offline mode on, overriding an explicit
opt-out in the environment; provisioning imports
:mod:`mouseion_nlp.languages` instead and keeps network access.
"""

import os

os.environ["HF_HUB_OFFLINE"] = "1"
# huggingface_hub treats TRANSFORMERS_OFFLINE as a fallback for HF_HUB_OFFLINE;
# setting both keeps deployments that already use the transformers name offline.
os.environ["TRANSFORMERS_OFFLINE"] = "1"
