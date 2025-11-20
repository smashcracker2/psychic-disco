from django.shortcuts import redirect
from django.contrib.auth.decorators import login_required
from django.contrib.auth.models import User
from django.contrib import messages
from django.http import JsonResponse
from files.models import File
from .models import Transfer

@login_required
def share_file(request):
    if request.method == 'POST':
        file_id = request.POST.get('file_id')
        user_ids = request.POST.getlist('user_ids')
        
        if not file_id or not user_ids:
            messages.error(request, 'Invalid request. Please select a file and at least one recipient.')
            return redirect('dashboard')
        
        try:
            file_obj = File.objects.get(pk=file_id, owner=request.user)
        except File.DoesNotExist:
            messages.error(request, 'File not found or you do not have permission to share it.')
            return redirect('dashboard')
        
        # Create transfers for each selected user
        created_count = 0
        for user_id in user_ids:
            try:
                recipient = User.objects.get(pk=user_id)
                Transfer.objects.create(
                    file=file_obj,
                    from_user=request.user,
                    to_username=recipient.username
                )
                created_count += 1
            except User.DoesNotExist:
                continue
        
        if created_count > 0:
            messages.success(request, f'File shared with {created_count} user(s). Transfer(s) queued.')
        else:
            messages.error(request, 'No valid recipients found.')
        
        return redirect('dashboard')
    
    return redirect('dashboard')


@login_required
def transfer_status(request):
    transfers = Transfer.objects.filter(from_user=request.user).values(
        'id', 'status', 'progress', 'transfer_speed_mbps', 'eta_seconds'
    )
    data = []
    for t in transfers:
        data.append({
            "id": t["id"],
            "status": t["status"],
            "progress": t["progress"],
            "transfer_speed_mbps": t["transfer_speed_mbps"],
            "eta_seconds": t["eta_seconds"],
        })
    return JsonResponse({"transfers": data})

