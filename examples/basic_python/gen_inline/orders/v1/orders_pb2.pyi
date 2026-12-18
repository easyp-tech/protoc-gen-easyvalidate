import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import field_mask_pb2 as _field_mask_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from val.v1 import val_pb2 as _val_pb2
from validate import validate_pb2 as _validate_pb2_1
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import Any as _Any, ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class OrderStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ORDER_STATUS_UNSPECIFIED: _ClassVar[OrderStatus]
    ORDER_STATUS_PENDING: _ClassVar[OrderStatus]
    ORDER_STATUS_CONFIRMED: _ClassVar[OrderStatus]
ORDER_STATUS_UNSPECIFIED: OrderStatus
ORDER_STATUS_PENDING: OrderStatus
ORDER_STATUS_CONFIRMED: OrderStatus

class ShippingAddress(_message.Message):
    __slots__ = ("city", "zip_code", "internal_notes")
    CITY_FIELD_NUMBER: _ClassVar[int]
    ZIP_CODE_FIELD_NUMBER: _ClassVar[int]
    INTERNAL_NOTES_FIELD_NUMBER: _ClassVar[int]
    city: str
    zip_code: str
    internal_notes: str
    def __init__(self, city: _Optional[str] = ..., zip_code: _Optional[str] = ..., internal_notes: _Optional[str] = ...) -> None: ...

class CreateOrderRequest(_message.Message):
    __slots__ = ("id", "customer_email", "total_cents", "status", "shipping", "promo_code", "created_at", "deliver_by", "update_mask")
    ID_FIELD_NUMBER: _ClassVar[int]
    CUSTOMER_EMAIL_FIELD_NUMBER: _ClassVar[int]
    TOTAL_CENTS_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SHIPPING_FIELD_NUMBER: _ClassVar[int]
    PROMO_CODE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    DELIVER_BY_FIELD_NUMBER: _ClassVar[int]
    UPDATE_MASK_FIELD_NUMBER: _ClassVar[int]
    id: str
    customer_email: str
    total_cents: int
    status: OrderStatus
    shipping: ShippingAddress
    promo_code: str
    created_at: _timestamp_pb2.Timestamp
    deliver_by: _timestamp_pb2.Timestamp
    update_mask: _field_mask_pb2.FieldMask
    def __init__(self, id: _Optional[str] = ..., customer_email: _Optional[str] = ..., total_cents: _Optional[int] = ..., status: _Optional[_Union[OrderStatus, str]] = ..., shipping: _Optional[_Union[ShippingAddress, _Mapping[_Any, _Any]]] = ..., promo_code: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping[_Any, _Any]]] = ..., deliver_by: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping[_Any, _Any]]] = ..., update_mask: _Optional[_Union[_field_mask_pb2.FieldMask, _Mapping[_Any, _Any]]] = ...) -> None: ...

class CatalogItem(_message.Message):
    __slots__ = ("item_id", "sku", "list_cents", "sale_cents", "tags", "stock_by_region")
    class StockByRegionEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    SKU_FIELD_NUMBER: _ClassVar[int]
    LIST_CENTS_FIELD_NUMBER: _ClassVar[int]
    SALE_CENTS_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    STOCK_BY_REGION_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    sku: str
    list_cents: int
    sale_cents: int
    tags: _containers.RepeatedScalarFieldContainer[str]
    stock_by_region: _containers.ScalarMap[str, int]
    def __init__(self, item_id: _Optional[str] = ..., sku: _Optional[str] = ..., list_cents: _Optional[int] = ..., sale_cents: _Optional[int] = ..., tags: _Optional[_Iterable[str]] = ..., stock_by_region: _Optional[_Mapping[str, int]] = ...) -> None: ...

class LegacyCustomer(_message.Message):
    __slots__ = ("email", "age", "skipped_address")
    EMAIL_FIELD_NUMBER: _ClassVar[int]
    AGE_FIELD_NUMBER: _ClassVar[int]
    SKIPPED_ADDRESS_FIELD_NUMBER: _ClassVar[int]
    email: str
    age: int
    skipped_address: ShippingAddress
    def __init__(self, email: _Optional[str] = ..., age: _Optional[int] = ..., skipped_address: _Optional[_Union[ShippingAddress, _Mapping[_Any, _Any]]] = ...) -> None: ...

class CategoryNode(_message.Message):
    __slots__ = ("name", "parent", "children")
    NAME_FIELD_NUMBER: _ClassVar[int]
    PARENT_FIELD_NUMBER: _ClassVar[int]
    CHILDREN_FIELD_NUMBER: _ClassVar[int]
    name: str
    parent: CategoryNode
    children: _containers.RepeatedCompositeFieldContainer[CategoryNode]
    def __init__(self, name: _Optional[str] = ..., parent: _Optional[_Union[CategoryNode, _Mapping[_Any, _Any]]] = ..., children: _Optional[_Iterable[_Union[CategoryNode, _Mapping[_Any, _Any]]]] = ...) -> None: ...

class PingRequest(_message.Message):
    __slots__ = ("nonce",)
    NONCE_FIELD_NUMBER: _ClassVar[int]
    nonce: str
    def __init__(self, nonce: _Optional[str] = ...) -> None: ...
