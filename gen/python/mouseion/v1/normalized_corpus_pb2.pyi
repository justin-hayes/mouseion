from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import Any as _Any, ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetCapabilitiesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetCapabilitiesResponse(_message.Message):
    __slots__ = ("languages",)
    LANGUAGES_FIELD_NUMBER: _ClassVar[int]
    languages: _containers.RepeatedCompositeFieldContainer[LanguageCapability]
    def __init__(self, languages: _Optional[_Iterable[_Union[LanguageCapability, _Mapping[_Any, _Any]]]] = ...) -> None: ...

class LanguageCapability(_message.Message):
    __slots__ = ("language", "display_name", "model_version", "supported_features", "ready", "normalization_profile", "normalization_version", "native_tag_scheme")
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    MODEL_VERSION_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FEATURES_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    NORMALIZATION_PROFILE_FIELD_NUMBER: _ClassVar[int]
    NORMALIZATION_VERSION_FIELD_NUMBER: _ClassVar[int]
    NATIVE_TAG_SCHEME_FIELD_NUMBER: _ClassVar[int]
    language: str
    display_name: str
    model_version: str
    supported_features: _containers.RepeatedScalarFieldContainer[str]
    ready: bool
    normalization_profile: str
    normalization_version: str
    native_tag_scheme: str
    def __init__(self, language: _Optional[str] = ..., display_name: _Optional[str] = ..., model_version: _Optional[str] = ..., supported_features: _Optional[_Iterable[str]] = ..., ready: _Optional[bool] = ..., normalization_profile: _Optional[str] = ..., normalization_version: _Optional[str] = ..., native_tag_scheme: _Optional[str] = ...) -> None: ...

class AnalyzeRequest(_message.Message):
    __slots__ = ("language", "document_text", "source_document")
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_TEXT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    language: str
    document_text: str
    source_document: SourceDocument
    def __init__(self, language: _Optional[str] = ..., document_text: _Optional[str] = ..., source_document: _Optional[_Union[SourceDocument, _Mapping[_Any, _Any]]] = ...) -> None: ...

class NormalizedCorpus(_message.Message):
    __slots__ = ("schema_version", "language", "sentences", "source_documents", "analysis", "normalization_profile", "native_tag_scheme")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    SENTENCES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    ANALYSIS_FIELD_NUMBER: _ClassVar[int]
    NORMALIZATION_PROFILE_FIELD_NUMBER: _ClassVar[int]
    NATIVE_TAG_SCHEME_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    language: str
    sentences: _containers.RepeatedCompositeFieldContainer[Sentence]
    source_documents: _containers.RepeatedCompositeFieldContainer[SourceDocument]
    analysis: AnalysisProvenance
    normalization_profile: NormalizationProfile
    native_tag_scheme: str
    def __init__(self, schema_version: _Optional[str] = ..., language: _Optional[str] = ..., sentences: _Optional[_Iterable[_Union[Sentence, _Mapping[_Any, _Any]]]] = ..., source_documents: _Optional[_Iterable[_Union[SourceDocument, _Mapping[_Any, _Any]]]] = ..., analysis: _Optional[_Union[AnalysisProvenance, _Mapping[_Any, _Any]]] = ..., normalization_profile: _Optional[_Union[NormalizationProfile, _Mapping[_Any, _Any]]] = ..., native_tag_scheme: _Optional[str] = ...) -> None: ...

class Sentence(_message.Message):
    __slots__ = ("text", "tokens", "location", "unprinted_nodes", "multiword_tokens", "named_entities")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    TOKENS_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    UNPRINTED_NODES_FIELD_NUMBER: _ClassVar[int]
    MULTIWORD_TOKENS_FIELD_NUMBER: _ClassVar[int]
    NAMED_ENTITIES_FIELD_NUMBER: _ClassVar[int]
    text: str
    tokens: _containers.RepeatedCompositeFieldContainer[Token]
    location: SourceLocation
    unprinted_nodes: _containers.RepeatedCompositeFieldContainer[UnprintedSyntaxNode]
    multiword_tokens: _containers.RepeatedCompositeFieldContainer[MultiwordToken]
    named_entities: _containers.RepeatedCompositeFieldContainer[NamedEntity]
    def __init__(self, text: _Optional[str] = ..., tokens: _Optional[_Iterable[_Union[Token, _Mapping[_Any, _Any]]]] = ..., location: _Optional[_Union[SourceLocation, _Mapping[_Any, _Any]]] = ..., unprinted_nodes: _Optional[_Iterable[_Union[UnprintedSyntaxNode, _Mapping[_Any, _Any]]]] = ..., multiword_tokens: _Optional[_Iterable[_Union[MultiwordToken, _Mapping[_Any, _Any]]]] = ..., named_entities: _Optional[_Iterable[_Union[NamedEntity, _Mapping[_Any, _Any]]]] = ...) -> None: ...

class NamedEntity(_message.Message):
    __slots__ = ("first_word_ordinal", "last_word_ordinal", "type")
    FIRST_WORD_ORDINAL_FIELD_NUMBER: _ClassVar[int]
    LAST_WORD_ORDINAL_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    first_word_ordinal: int
    last_word_ordinal: int
    type: str
    def __init__(self, first_word_ordinal: _Optional[int] = ..., last_word_ordinal: _Optional[int] = ..., type: _Optional[str] = ...) -> None: ...

class MultiwordToken(_message.Message):
    __slots__ = ("first_word_ordinal", "last_word_ordinal", "written_form", "location")
    FIRST_WORD_ORDINAL_FIELD_NUMBER: _ClassVar[int]
    LAST_WORD_ORDINAL_FIELD_NUMBER: _ClassVar[int]
    WRITTEN_FORM_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    first_word_ordinal: int
    last_word_ordinal: int
    written_form: str
    location: SourceLocation
    def __init__(self, first_word_ordinal: _Optional[int] = ..., last_word_ordinal: _Optional[int] = ..., written_form: _Optional[str] = ..., location: _Optional[_Union[SourceLocation, _Mapping[_Any, _Any]]] = ...) -> None: ...

class UnprintedSyntaxNode(_message.Message):
    __slots__ = ("source_id", "dependency", "head_token_ordinal", "head_unprinted_node")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCY_FIELD_NUMBER: _ClassVar[int]
    HEAD_TOKEN_ORDINAL_FIELD_NUMBER: _ClassVar[int]
    HEAD_UNPRINTED_NODE_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    dependency: str
    head_token_ordinal: int
    head_unprinted_node: str
    def __init__(self, source_id: _Optional[str] = ..., dependency: _Optional[str] = ..., head_token_ordinal: _Optional[int] = ..., head_unprinted_node: _Optional[str] = ...) -> None: ...

class Token(_message.Message):
    __slots__ = ("surface", "raw_lemma", "pos", "canonical_lemma", "morphology", "location", "dependency", "head", "head_unprinted_node", "native_tag")
    class MorphologyEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    SURFACE_FIELD_NUMBER: _ClassVar[int]
    RAW_LEMMA_FIELD_NUMBER: _ClassVar[int]
    POS_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_LEMMA_FIELD_NUMBER: _ClassVar[int]
    MORPHOLOGY_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCY_FIELD_NUMBER: _ClassVar[int]
    HEAD_FIELD_NUMBER: _ClassVar[int]
    HEAD_UNPRINTED_NODE_FIELD_NUMBER: _ClassVar[int]
    NATIVE_TAG_FIELD_NUMBER: _ClassVar[int]
    surface: str
    raw_lemma: str
    pos: str
    canonical_lemma: str
    morphology: _containers.ScalarMap[str, str]
    location: SourceLocation
    dependency: str
    head: int
    head_unprinted_node: str
    native_tag: str
    def __init__(self, surface: _Optional[str] = ..., raw_lemma: _Optional[str] = ..., pos: _Optional[str] = ..., canonical_lemma: _Optional[str] = ..., morphology: _Optional[_Mapping[str, str]] = ..., location: _Optional[_Union[SourceLocation, _Mapping[_Any, _Any]]] = ..., dependency: _Optional[str] = ..., head: _Optional[int] = ..., head_unprinted_node: _Optional[str] = ..., native_tag: _Optional[str] = ...) -> None: ...

class SourceDocument(_message.Message):
    __slots__ = ("id", "source_identifier", "title")
    ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_IDENTIFIER_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    id: str
    source_identifier: str
    title: str
    def __init__(self, id: _Optional[str] = ..., source_identifier: _Optional[str] = ..., title: _Optional[str] = ...) -> None: ...

class AnalysisProvenance(_message.Message):
    __slots__ = ("run_id", "analyzed_at", "analyzer_name", "analyzer_version", "named_entity_labels")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    ANALYZED_AT_FIELD_NUMBER: _ClassVar[int]
    ANALYZER_NAME_FIELD_NUMBER: _ClassVar[int]
    ANALYZER_VERSION_FIELD_NUMBER: _ClassVar[int]
    NAMED_ENTITY_LABELS_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    analyzed_at: str
    analyzer_name: str
    analyzer_version: str
    named_entity_labels: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, run_id: _Optional[str] = ..., analyzed_at: _Optional[str] = ..., analyzer_name: _Optional[str] = ..., analyzer_version: _Optional[str] = ..., named_entity_labels: _Optional[_Iterable[str]] = ...) -> None: ...

class NormalizationProfile(_message.Message):
    __slots__ = ("name", "version")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    name: str
    version: str
    def __init__(self, name: _Optional[str] = ..., version: _Optional[str] = ...) -> None: ...

class SourceLocation(_message.Message):
    __slots__ = ("source_document_id", "chapter", "section", "start_offset", "end_offset")
    SOURCE_DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CHAPTER_FIELD_NUMBER: _ClassVar[int]
    SECTION_FIELD_NUMBER: _ClassVar[int]
    START_OFFSET_FIELD_NUMBER: _ClassVar[int]
    END_OFFSET_FIELD_NUMBER: _ClassVar[int]
    source_document_id: str
    chapter: str
    section: str
    start_offset: int
    end_offset: int
    def __init__(self, source_document_id: _Optional[str] = ..., chapter: _Optional[str] = ..., section: _Optional[str] = ..., start_offset: _Optional[int] = ..., end_offset: _Optional[int] = ...) -> None: ...
