// This is a generated file - do not edit.
//
// Generated from bench/v1/bench.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports
// ignore_for_file: unused_import

import 'dart:convert' as $convert;
import 'dart:core' as $core;
import 'dart:typed_data' as $typed_data;

@$core.Deprecated('Use roleDescriptor instead')
const Role$json = {
  '1': 'Role',
  '2': [
    {'1': 'ROLE_UNSPECIFIED', '2': 0},
    {'1': 'ROLE_MEMBER', '2': 1},
    {'1': 'ROLE_ADMIN', '2': 2},
  ],
};

/// Descriptor for `Role`. Decode as a `google.protobuf.EnumDescriptorProto`.
final $typed_data.Uint8List roleDescriptor = $convert.base64Decode(
    'CgRSb2xlEhQKEFJPTEVfVU5TUEVDSUZJRUQQABIPCgtST0xFX01FTUJFUhABEg4KClJPTEVfQU'
    'RNSU4QAg==');

@$core.Deprecated('Use smallUserDescriptor instead')
const SmallUser$json = {
  '1': 'SmallUser',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
    {'1': 'email', '3': 2, '4': 1, '5': 9, '8': {}, '10': 'email'},
    {'1': 'name', '3': 3, '4': 1, '5': 9, '8': {}, '10': 'name'},
    {'1': 'age', '3': 4, '4': 1, '5': 5, '8': {}, '10': 'age'},
    {
      '1': 'role',
      '3': 5,
      '4': 1,
      '5': 14,
      '6': '.bench.v1.Role',
      '8': {},
      '10': 'role'
    },
  ],
};

/// Descriptor for `SmallUser`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List smallUserDescriptor = $convert.base64Decode(
    'CglTbWFsbFVzZXISGwoCaWQYASABKAlCC7pICHIDsAEByAEBUgJpZBIdCgVlbWFpbBgCIAEoCU'
    'IHukgEcgJgAVIFZW1haWwSHQoEbmFtZRgDIAEoCUIJukgGcgQQAhhAUgRuYW1lEhsKA2FnZRgE'
    'IAEoBUIJukgGGgQYeCgSUgNhZ2USLgoEcm9sZRgFIAEoDjIOLmJlbmNoLnYxLlJvbGVCCrpIB4'
    'IBBBABIABSBHJvbGU=');

@$core.Deprecated('Use orderItemDescriptor instead')
const OrderItem$json = {
  '1': 'OrderItem',
  '2': [
    {'1': 'item_id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'itemId'},
    {'1': 'sku', '3': 2, '4': 1, '5': 9, '8': {}, '10': 'sku'},
    {'1': 'price_cents', '3': 3, '4': 1, '5': 3, '8': {}, '10': 'priceCents'},
    {'1': 'quantity', '3': 4, '4': 1, '5': 5, '8': {}, '10': 'quantity'},
    {'1': 'tags', '3': 5, '4': 3, '5': 9, '8': {}, '10': 'tags'},
  ],
};

/// Descriptor for `OrderItem`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List orderItemDescriptor = $convert.base64Decode(
    'CglPcmRlckl0ZW0SIQoHaXRlbV9pZBgBIAEoCUIIukgFcgOwAQFSBml0ZW1JZBIsCgNza3UYAi'
    'ABKAlCGrpIF3IVMhNeW0EtWl17M30tWzAtOV17NH0kUgNza3USKAoLcHJpY2VfY2VudHMYAyAB'
    'KANCB7pIBCICIABSCnByaWNlQ2VudHMSJQoIcXVhbnRpdHkYBCABKAVCCbpIBhoEGGQoAVIIcX'
    'VhbnRpdHkSJgoEdGFncxgFIAMoCUISukgPkgEMEAUYASIGcgQQAhgQUgR0YWdz');

@$core.Deprecated('Use largeBatchDescriptor instead')
const LargeBatch$json = {
  '1': 'LargeBatch',
  '2': [
    {'1': 'batch_id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'batchId'},
    {
      '1': 'customer_email',
      '3': 2,
      '4': 1,
      '5': 9,
      '8': {},
      '10': 'customerEmail'
    },
    {
      '1': 'items',
      '3': 3,
      '4': 3,
      '5': 11,
      '6': '.bench.v1.OrderItem',
      '8': {},
      '10': 'items'
    },
  ],
};

/// Descriptor for `LargeBatch`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List largeBatchDescriptor = $convert.base64Decode(
    'CgpMYXJnZUJhdGNoEiMKCGJhdGNoX2lkGAEgASgJQgi6SAVyA7ABAVIHYmF0Y2hJZBIuCg5jdX'
    'N0b21lcl9lbWFpbBgCIAEoCUIHukgEcgJgAVINY3VzdG9tZXJFbWFpbBIzCgVpdGVtcxgDIAMo'
    'CzITLmJlbmNoLnYxLk9yZGVySXRlbUIIukgFkgECCAFSBWl0ZW1z');

@$core.Deprecated('Use customCELOrderDescriptor instead')
const CustomCELOrder$json = {
  '1': 'CustomCELOrder',
  '2': [
    {
      '1': 'created_at',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'createdAt'
    },
    {
      '1': 'deliver_by',
      '3': 2,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'deliverBy'
    },
    {'1': 'subtotal_cents', '3': 3, '4': 1, '5': 3, '10': 'subtotalCents'},
    {'1': 'discount_cents', '3': 4, '4': 1, '5': 3, '10': 'discountCents'},
    {'1': 'scores', '3': 5, '4': 3, '5': 5, '10': 'scores'},
  ],
  '7': {},
};

/// Descriptor for `CustomCELOrder`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List customCELOrderDescriptor = $convert.base64Decode(
    'Cg5DdXN0b21DRUxPcmRlchI5CgpjcmVhdGVkX2F0GAEgASgLMhouZ29vZ2xlLnByb3RvYnVmLl'
    'RpbWVzdGFtcFIJY3JlYXRlZEF0EjkKCmRlbGl2ZXJfYnkYAiABKAsyGi5nb29nbGUucHJvdG9i'
    'dWYuVGltZXN0YW1wUglkZWxpdmVyQnkSJQoOc3VidG90YWxfY2VudHMYAyABKANSDXN1YnRvdG'
    'FsQ2VudHMSJQoOZGlzY291bnRfY2VudHMYBCABKANSDWRpc2NvdW50Q2VudHMSFgoGc2NvcmVz'
    'GAUgAygFUgZzY29yZXM6qAK6SKQCGlYKDG9yZGVyLndpbmRvdxIjZGVsaXZlcl9ieSBtdXN0IG'
    'JlIGFmdGVyIGNyZWF0ZWRfYXQaIXRoaXMuZGVsaXZlcl9ieSA+IHRoaXMuY3JlYXRlZF9hdBp5'
    'Cg5vcmRlci5kaXNjb3VudBIfZGlzY291bnQgY2Fubm90IGV4Y2VlZCBzdWJ0b3RhbBpGdGhpcy'
    '5kaXNjb3VudF9jZW50cyA+PSAwICYmIHRoaXMuZGlzY291bnRfY2VudHMgPD0gdGhpcy5zdWJ0'
    'b3RhbF9jZW50cxpPChVvcmRlci5zY29yZXNfcG9zaXRpdmUSG2FsbCBzY29yZXMgbXVzdCBiZS'
    'Bwb3NpdGl2ZRoZdGhpcy5zY29yZXMuYWxsKHgsIHggPiAwKQ==');

@$core.Deprecated('Use numericBulkDescriptor instead')
const NumericBulk$json = {
  '1': 'NumericBulk',
  '2': [
    {'1': 'values', '3': 1, '4': 3, '5': 1, '8': {}, '10': 'values'},
  ],
};

/// Descriptor for `NumericBulk`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List numericBulkDescriptor = $convert.base64Decode(
    'CgtOdW1lcmljQnVsaxIkCgZ2YWx1ZXMYASADKAFCDLpICZIBBiIEEgJAAVIGdmFsdWVz');
