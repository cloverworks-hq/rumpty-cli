package commands

import (
	"github.com/spf13/cobra"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/workspace"
)

func newWorkspacesCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "workspaces",
		Aliases: []string{"ws", "workspace"},
		Short:   "List workspaces you can access",
		Long:    "List Rumpty workspaces for the authenticated user.",
		Example: `  rumpty login
  rumpty workspaces
  rumpty ws
  rumpty ws -o json
  rumpty ws use prod-team`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return workspace.List(cmd.Context(), rt, format)
		},
	}
	addOutputFlag(cmd, &output)
	cmd.AddCommand(newWSMembersCmd(rt))
	cmd.AddCommand(newWSInvitationsCmd(rt))
	cmd.AddCommand(newWSInviteCmd(rt))
	cmd.AddCommand(newWSRemoveCmd(rt))
	cmd.AddCommand(newWSRoleCmd(rt))
	cmd.AddCommand(newWSUseCmd(rt))
	cmd.AddCommand(newWSCurrentCmd(rt))
	return cmd
}

func newWSUseCmd(rt *app.Runtime) *cobra.Command {
	var clearDefault bool
	cmd := &cobra.Command{
		Use:   "use <workspace>",
		Short: "Set the default workspace",
		Long:  "Save a default workspace for commands run without --ws or $" + config.EnvWorkspace + ". The default belongs to the current login and API URL, and rumpty logout removes it.",
		Example: `  rumpty ws use prod-team
  rumpty ws use --clear`,
		Args: func(cmd *cobra.Command, args []string) error {
			if clearDefault {
				return cobra.NoArgs(cmd, args)
			}
			return exactArgs(1, "missing workspace slug")(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if clearDefault {
				return workspace.ClearDefault(rt)
			}
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return workspace.Use(cmd.Context(), rt, args[0])
		},
		ValidArgsFunction: completeWorkspaceSlugs(rt),
	}
	cmd.Flags().BoolVar(&clearDefault, "clear", false, "Remove the default workspace")
	return cmd
}

func newWSCurrentCmd(rt *app.Runtime) *cobra.Command {
	return &cobra.Command{
		Use:     "current",
		Short:   "Show the workspace commands will use, and where it comes from",
		Example: `  rumpty ws current`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return workspace.Current(rt)
		},
	}
}

func newWSMembersCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "members <workspace>",
		Short: "List a workspace's members",
		Example: `  rumpty ws members prod-team
  rumpty ws members prod-team -o json`,
		Args: exactArgs(1, "missing workspace name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return workspace.ListMembers(cmd.Context(), rt, args[0], format)
		},
	}
	addOutputFlag(cmd, &output)
	return cmd
}

func newWSInvitationsCmd(rt *app.Runtime) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "invitations [workspace]",
		Short: "List a workspace's pending invitations",
		Long:  "List the pending invitations of a workspace. Accepted, revoked and expired invitations are not listed.",
		Example: `  rumpty ws invitations prod-team
  rumpty ws invitations prod-team -o json
  rumpty ws invitations revoke prod-team ada@example.com`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			wsRef := ""
			if len(args) == 1 {
				wsRef = args[0]
			}
			format, err := outputFormat(output)
			if err != nil {
				return err
			}
			return workspace.ListInvitations(cmd.Context(), rt, wsRef, format)
		},
	}
	addOutputFlag(cmd, &output)

	revoke := &cobra.Command{
		Use:   "revoke <workspace> <invitation>",
		Short: "Revoke a pending invitation",
		Long:  "Revoke a pending workspace invitation by uid or email. Its link stops working straight away.",
		Example: `  rumpty ws invitations revoke prod-team 019a8f30-4c5d-7e6f-8a9b-0c1d2e3f4a5b
  rumpty ws invitations revoke prod-team ada@example.com`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return workspace.RevokeInvitation(cmd.Context(), rt, args[0], args[1])
		},
	}
	cmd.AddCommand(revoke)
	return cmd
}

func newWSInviteCmd(rt *app.Runtime) *cobra.Command {
	var role string
	cmd := &cobra.Command{
		Use:   "invite <workspace> <email>",
		Short: "Invite someone to a workspace",
		Long:  "Email an invitation to join a workspace. The email contains a link with a secret token that never comes back through the API. Invitations expire after 72 hours.",
		Example: `  rumpty ws invite prod-team ada@example.com
  rumpty ws invite prod-team ada@example.com --role viewer`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return workspace.Invite(cmd.Context(), rt, args[0], args[1], role)
		},
	}
	cmd.Flags().StringVar(&role, "role", "developer", "Role the invitee gets when they accept: admin, developer, viewer or billing. Only the owner can invite someone as billing")
	return cmd
}

func newWSRemoveCmd(rt *app.Runtime) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "remove <workspace> <member>",
		Short:   "Remove a member from a workspace",
		Long:    "Remove a member from a workspace by username, email or membership uid. They lose access immediately; resources they created stay. You cannot remove yourself or the owner.",
		Example: `  rumpty ws remove prod-team ada@example.com`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return workspace.RmMember(cmd.Context(), rt, args[0], args[1], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip the confirmation prompt")
	return cmd
}

func newWSRoleCmd(rt *app.Runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "role <workspace> <member> <role>",
		Short:   "Change a member's role",
		Long:    "Change a member's role to admin, developer, viewer or billing. The new permissions apply to their next request.\n\nThe billing role can see what the workspace costs and pay the owner's bill, and nothing else. Only the owner can give or change it.",
		Example: `  rumpty ws role prod-team ada@example.com viewer`,
		Args:    cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rt.Config.ValidateForAuth(); err != nil {
				return config.NewUsageError("%v", err)
			}
			return workspace.SetRole(cmd.Context(), rt, args[0], args[1], args[2])
		},
	}
	return cmd
}
