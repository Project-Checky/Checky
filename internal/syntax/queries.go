package syntax

// The queries. What a capture means is written at the reader that uses it.

const javaSymbols = `
(package_declaration [(scoped_identifier) (identifier)] @package)
(import_declaration) @import
[(class_declaration name: (identifier) @type)
 (interface_declaration name: (identifier) @type)
 (enum_declaration name: (identifier) @type)
 (record_declaration name: (identifier) @type)
 (annotation_type_declaration name: (identifier) @type)]
[(method_declaration name: (identifier) @function)
 (constructor_declaration name: (identifier) @function)
 (compact_constructor_declaration name: (identifier) @function)]
[(if_statement) (for_statement) (enhanced_for_statement) (while_statement) (do_statement)
 (catch_clause) (ternary_expression)] @decision
(switch_label "case") @decision
(binary_expression operator: ["&&" "||"]) @decision
(type_identifier) @ref
(type_parameter (type_identifier) @tparam)
(scoped_type_identifier (_) (type_identifier) @qualified)
(method_invocation object: (identifier) @ref)
(field_access object: (identifier) @ref)
(method_reference . (identifier) @ref)
(marker_annotation name: (identifier) @ref)
(annotation name: (identifier) @ref)
(marker_annotation name: (scoped_identifier scope: (identifier) @ref))
(annotation name: (scoped_identifier scope: (identifier) @ref))
[(line_comment) (block_comment)] @comment
`

// typescriptSymbols also reads .tsx files. The type "import('x').Y" is an import_type in this grammar.
const typescriptSymbols = `
(import_statement source: (string) @import)
(export_statement source: (string) @export)
(call_expression function: (import) arguments: (arguments . (string) @dynamic))
(import_type . (string) @dynamic)
[(class_declaration name: (type_identifier) @type)
 (abstract_class_declaration name: (type_identifier) @type)
 (interface_declaration name: (type_identifier) @type)
 (enum_declaration name: (identifier) @type)
 (type_alias_declaration name: (type_identifier) @type)]
[(function_declaration name: (identifier) @function)
 (generator_function_declaration name: (identifier) @function)
 (method_definition name: (_) @function)
 (variable_declarator name: (identifier) @function value: [(arrow_function) (function_expression)])
 (public_field_definition name: (property_identifier) @function value: [(arrow_function) (function_expression)])]
[(if_statement) (for_statement) (for_in_statement) (while_statement) (do_statement)
 (catch_clause) (ternary_expression) (switch_case)] @decision
(binary_expression operator: ["&&" "||" "??"]) @decision
`

const goSymbols = `
(package_clause (package_identifier) @package)
(import_spec) @import
(type_spec name: (type_identifier) @type)
[(function_declaration name: (identifier) @function)
 (method_declaration name: (field_identifier) @function)]
[(if_statement) (for_statement) (expression_case) (type_case) (communication_case)] @decision
(binary_expression operator: ["&&" "||"]) @decision
(source_file [(const_declaration (const_spec name: (identifier) @name))
              (var_declaration (var_spec name: (identifier) @name))
              (function_declaration name: (identifier) @name)
              (type_declaration (type_spec name: (type_identifier) @name))])
(selector_expression operand: (identifier) field: (field_identifier)) @qualified
(qualified_type) @qualified
(type_identifier) @ref
(call_expression function: (identifier) @ref)
`

const phpSymbols = `
(namespace_definition name: (namespace_name) @package)
(namespace_use_declaration) @import
[(class_declaration name: (name) @type)
 (interface_declaration name: (name) @type)
 (trait_declaration name: (name) @type)
 (enum_declaration name: (name) @type)]
[(function_definition name: (name) @function)
 (method_declaration name: (name) @function)]
[(if_statement) (else_if_clause) (for_statement) (foreach_statement) (while_statement) (do_statement)
 (catch_clause) (conditional_expression) (case_statement) (match_conditional_expression)] @decision
(binary_expression operator: ["&&" "||" "and" "or" "??"]) @decision
[(named_type (name) @ref)
 (base_clause (name) @ref)
 (class_interface_clause (name) @ref)
 (use_declaration (name) @ref)
 (attribute (name) @ref)
 (object_creation_expression (name) @ref)
 (scoped_call_expression scope: (name) @ref)
 (class_constant_access_expression . (name) @ref)
 (scoped_property_access_expression scope: (name) @ref)]
(qualified_name) @qualified
`

const (
	javaAnnotations   = `[(marker_annotation) (annotation)] @annotation`
	typescriptCallees = `(call_expression function: [(identifier) (member_expression)] @callee)`
)

const javaCalls = `
(method_invocation) @call
(variable_declarator) @variable
(return_statement (_) @returned)
[(method_declaration) (constructor_declaration)] @method
[(formal_parameter name: (identifier) @unstated)
 (lambda_expression parameters: (identifier) @unstated)
 (inferred_parameters (identifier) @unstated)
 (enhanced_for_statement name: (identifier) @unstated)
 (catch_formal_parameter name: (identifier) @unstated)
 (resource name: (identifier) @unstated)
 (instanceof_expression name: (identifier) @unstated)
 (record_pattern_component (identifier) @unstated)
 (type_pattern (identifier) @unstated)]
[(assignment_expression left: (identifier) @assigned)
 (assignment_expression left: (field_access field: (identifier) @assigned))]
`
