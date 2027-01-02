package runtimesettings_test

import (
	"errors"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	coreperms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/pkg/runtimesettings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegistry_RegisterAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("registers all supported types and orders deterministically", func(t *testing.T) {
		t.Parallel()
		reg := runtimesettings.NewRegistry()
		err := reg.Register(
			runtimesettings.Definition{
				Key:      "osago24.uzum_payouts",
				Group:    runtimesettings.Group{Key: "osago24", LabelKey: "Groups.Osago24", Order: 20},
				LabelKey: "Osago24.UzumPayouts",
				Type:     runtimesettings.TypeBool,
				Default:  false,
			},
			runtimesettings.Definition{
				Key:      "insurance.brv",
				Group:    runtimesettings.Group{Key: "insurance", LabelKey: "Groups.Insurance", Order: 10},
				LabelKey: "Insurance.BRV",
				Unit:     "UZS",
				Type:     runtimesettings.TypeInt64,
				Default:  int64(375000),
				Validate: func(v any) error {
					if v.(int64) <= 0 {
						return errors.New("must be positive")
					}
					return nil
				},
			},
			runtimesettings.Definition{
				Key:      "analytics.threshold",
				Group:    runtimesettings.Group{Key: "analytics", LabelKey: "Groups.Analytics", Order: 30},
				LabelKey: "Analytics.Threshold",
				Unit:     "%",
				Type:     runtimesettings.TypeFloat64,
				Default:  0.85,
			},
			runtimesettings.Definition{
				Key:      "edo.timeout",
				Group:    runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 40},
				LabelKey: "Edo.Timeout",
				Type:     runtimesettings.TypeDuration,
				Default:  30 * time.Second,
			},
			runtimesettings.Definition{
				Key:      "edo.banner",
				Group:    runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 40},
				LabelKey: "Edo.Banner",
				Type:     runtimesettings.TypeString,
				Default:  "ok",
			},
			runtimesettings.Definition{
				Key:      "edo.mode",
				Group:    runtimesettings.Group{Key: "edo", LabelKey: "Groups.Edo", Order: 40},
				LabelKey: "Edo.Mode",
				Type:     runtimesettings.TypeEnum,
				Options: []runtimesettings.EnumOption{
					{Value: "strict", LabelKey: "Mode.Strict"},
					{Value: "lenient", LabelKey: "Mode.Lenient"},
				},
				Default: "strict",
			},
		)
		require.NoError(t, err)

		defs := reg.Definitions()
		require.Len(t, defs, 6)
		assert.Equal(t, "insurance.brv", defs[0].Key)
		assert.Equal(t, "osago24.uzum_payouts", defs[1].Key)
		assert.Equal(t, "analytics.threshold", defs[2].Key)
		assert.Equal(t, "edo.banner", defs[3].Key)
		assert.Equal(t, "edo.mode", defs[4].Key)
		assert.Equal(t, "edo.timeout", defs[5].Key)

		groups := reg.Groups()
		require.Len(t, groups, 4)
		assert.Equal(t, "insurance", groups[0].Key)
		assert.Equal(t, "osago24", groups[1].Key)
	})

	t.Run("rejects duplicate keys atomically", func(t *testing.T) {
		t.Parallel()
		reg := runtimesettings.NewRegistry()
		def := runtimesettings.Definition{
			Key:      "core.flag",
			Group:    runtimesettings.Group{Key: "core", LabelKey: "Core"},
			LabelKey: "Core.Flag",
			Type:     runtimesettings.TypeBool,
			Default:  true,
		}
		require.NoError(t, reg.Register(def))

		err := reg.Register(
			runtimesettings.Definition{
				Key:      "core.other",
				Group:    runtimesettings.Group{Key: "core", LabelKey: "Core"},
				LabelKey: "Core.Other",
				Type:     runtimesettings.TypeBool,
				Default:  false,
			},
			def,
		)
		require.ErrorIs(t, err, runtimesettings.ErrDuplicateKey)

		_, exists := reg.Get("core.other")
		assert.False(t, exists, "failed batch registration must not partially mutate registry")
	})

	t.Run("rejects invalid definitions", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			def  runtimesettings.Definition
		}{
			{
				name: "missing namespace dot",
				def: runtimesettings.Definition{
					Key: "flag", Group: runtimesettings.Group{Key: "core"}, LabelKey: "L", Type: runtimesettings.TypeBool, Default: true,
				},
			},
			{
				name: "uppercase key",
				def: runtimesettings.Definition{
					Key: "Core.Flag", Group: runtimesettings.Group{Key: "core"}, LabelKey: "L", Type: runtimesettings.TypeBool, Default: true,
				},
			},
			{
				name: "missing group key",
				def: runtimesettings.Definition{
					Key: "core.flag", LabelKey: "L", Type: runtimesettings.TypeBool, Default: true,
				},
			},
			{
				name: "missing label key",
				def: runtimesettings.Definition{
					Key: "core.flag", Group: runtimesettings.Group{Key: "core"}, Type: runtimesettings.TypeBool, Default: true,
				},
			},
			{
				name: "default type mismatch",
				def: runtimesettings.Definition{
					Key: "core.flag", Group: runtimesettings.Group{Key: "core"}, LabelKey: "L", Type: runtimesettings.TypeBool, Default: "true",
				},
			},
			{
				name: "enum without options",
				def: runtimesettings.Definition{
					Key: "core.mode", Group: runtimesettings.Group{Key: "core"}, LabelKey: "L", Type: runtimesettings.TypeEnum, Default: "a",
				},
			},
			{
				name: "enum default not in options",
				def: runtimesettings.Definition{
					Key: "core.mode", Group: runtimesettings.Group{Key: "core"}, LabelKey: "L", Type: runtimesettings.TypeEnum,
					Options: []runtimesettings.EnumOption{{Value: "a"}},
					Default: "b",
				},
			},
			{
				name: "default fails Validate hook",
				def: runtimesettings.Definition{
					Key: "insurance.brv", Group: runtimesettings.Group{Key: "insurance"}, LabelKey: "L", Type: runtimesettings.TypeInt64, Default: int64(-1),
					Validate: func(v any) error {
						if v.(int64) <= 0 {
							return errors.New("must be positive")
						}
						return nil
					},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				reg := runtimesettings.NewRegistry()
				err := reg.Register(tc.def)
				require.ErrorIs(t, err, runtimesettings.ErrInvalidDefinition)
			})
		}
	})
}

func TestParseJSONValue(t *testing.T) {
	t.Parallel()

	intDef := runtimesettings.Definition{Key: "insurance.brv", Type: runtimesettings.TypeInt64}
	val, err := runtimesettings.ParseJSONValue(intDef, []byte(`9007199254740993`))
	require.NoError(t, err)
	assert.Equal(t, int64(9007199254740993), val, "must preserve 64-bit integer precision")

	_, err = runtimesettings.ParseJSONValue(intDef, []byte(`12.5`))
	require.ErrorIs(t, err, runtimesettings.ErrTypeMismatch)

	durDef := runtimesettings.Definition{Key: "edo.timeout", Type: runtimesettings.TypeDuration}
	dVal, err := runtimesettings.ParseJSONValue(durDef, []byte(`"1h30m"`))
	require.NoError(t, err)
	assert.Equal(t, 90*time.Minute, dVal)

	_, err = runtimesettings.ParseJSONValue(durDef, []byte(`"not-a-duration"`))
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)

	enumDef := runtimesettings.Definition{
		Key:     "edo.mode",
		Type:    runtimesettings.TypeEnum,
		Options: []runtimesettings.EnumOption{{Value: "strict"}, {Value: "lenient"}},
	}
	eVal, err := runtimesettings.ParseJSONValue(enumDef, []byte(`"lenient"`))
	require.NoError(t, err)
	assert.Equal(t, "lenient", eVal)

	_, err = runtimesettings.ParseJSONValue(enumDef, []byte(`"unknown"`))
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)
}

func TestDefinitionPermissions(t *testing.T) {
	t.Parallel()

	def := runtimesettings.Definition{
		Key:             "insurance.brv",
		ReadPermission:  coreperms.RuntimeSettingsRead,
		WritePermission: coreperms.RuntimeSettingsUpdate,
	}

	noneUser := user.New("No", "Perms", nil, user.UILanguageEN)
	reader := user.New("Read", "Only", nil, user.UILanguageEN, user.WithPermissions([]permission.Permission{coreperms.RuntimeSettingsRead}))
	writer := user.New("Write", "All", nil, user.UILanguageEN, user.WithPermissions([]permission.Permission{coreperms.RuntimeSettingsRead, coreperms.RuntimeSettingsUpdate}))

	assert.False(t, def.CanRead(noneUser))
	assert.False(t, def.CanWrite(noneUser))

	assert.True(t, def.CanRead(reader))
	assert.False(t, def.CanWrite(reader))

	assert.True(t, def.CanRead(writer))
	assert.True(t, def.CanWrite(writer))

	readOnlyDef := runtimesettings.Definition{
		Key:            "core.readonly",
		ReadPermission: coreperms.RuntimeSettingsRead,
	}
	assert.True(t, readOnlyDef.CanRead(writer))
	assert.False(t, readOnlyDef.CanWrite(writer), "nil WritePermission must fail closed")
}

func TestRegistry_ValidateCallbackCanInspectRegistryWithoutDeadlock(t *testing.T) {
	t.Parallel()

	reg := runtimesettings.NewRegistry()
	require.NoError(t, reg.Register(runtimesettings.Definition{
		Key:      "core.base",
		Group:    runtimesettings.Group{Key: "core", LabelKey: "Groups.Core"},
		LabelKey: "Core.Base",
		Type:     runtimesettings.TypeInt64,
		Default:  int64(10),
	}))

	var sawBase bool
	err := reg.Register(runtimesettings.Definition{
		Key:      "core.derived",
		Group:    runtimesettings.Group{Key: "core"},
		LabelKey: "Core.Derived",
		Type:     runtimesettings.TypeInt64,
		Default:  int64(20),
		Validate: func(v any) error {
			baseDef, ok := reg.Get("core.base")
			sawBase = ok
			if ok && v.(int64) < baseDef.Default.(int64) {
				return errors.New("derived must be >= base")
			}
			return nil
		},
	})
	require.NoError(t, err)
	assert.True(t, sawBase)
}

func TestRegistry_GetReturnsCanonicalMergedGroup(t *testing.T) {
	t.Parallel()

	reg := runtimesettings.NewRegistry()
	require.NoError(t, reg.Register(
		runtimesettings.Definition{
			Key:      "core.a",
			Group:    runtimesettings.Group{Key: "core"},
			LabelKey: "Core.A",
			Type:     runtimesettings.TypeBool,
			Default:  false,
		},
		runtimesettings.Definition{
			Key:      "core.b",
			Group:    runtimesettings.Group{Key: "core", LabelKey: "Groups.Core", Order: 5},
			LabelKey: "Core.B",
			Type:     runtimesettings.TypeBool,
			Default:  true,
		},
	))

	defA, ok := reg.Get("core.a")
	require.True(t, ok)
	assert.Equal(t, "Groups.Core", defA.Group.LabelKey)
	assert.Equal(t, 5, defA.Group.Order)
}

func TestCodec_RejectsNULCharacters(t *testing.T) {
	t.Parallel()

	strDef := runtimesettings.Definition{Key: "core.banner", Type: runtimesettings.TypeString}
	_, err := runtimesettings.NormalizeValue(strDef, "a\x00b")
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)

	_, err = runtimesettings.ParseJSONValue(strDef, []byte(`"a\u0000b"`))
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)

	okStr, err := runtimesettings.ParseJSONValue(strDef, []byte(`"ordinary string"`))
	require.NoError(t, err)
	assert.Equal(t, "ordinary string", okStr)

	enumDef := runtimesettings.Definition{
		Key:     "core.mode",
		Type:    runtimesettings.TypeEnum,
		Options: []runtimesettings.EnumOption{{Value: "strict"}},
	}
	_, err = runtimesettings.NormalizeValue(enumDef, "strict\x00")
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)
	_, err = runtimesettings.ParseJSONValue(enumDef, []byte(`"strict\u0000"`))
	require.ErrorIs(t, err, runtimesettings.ErrValidationFailed)

	reg := runtimesettings.NewRegistry()
	err = reg.Register(runtimesettings.Definition{
		Key:      "core.bad_default",
		Group:    runtimesettings.Group{Key: "core"},
		LabelKey: "Core.BadDefault",
		Type:     runtimesettings.TypeString,
		Default:  "bad\x00default",
	})
	require.ErrorIs(t, err, runtimesettings.ErrInvalidDefinition)

	err = reg.Register(runtimesettings.Definition{
		Key:      "core.bad_enum",
		Group:    runtimesettings.Group{Key: "core"},
		LabelKey: "Core.BadEnum",
		Type:     runtimesettings.TypeEnum,
		Options:  []runtimesettings.EnumOption{{Value: "a\x00b"}},
		Default:  "a\x00b",
	})
	require.ErrorIs(t, err, runtimesettings.ErrInvalidDefinition)
}
